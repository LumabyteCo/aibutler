package iot_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LumabyteCo/aibutler/internal/iot"
)

// TestHAExecuteRejectsEntityIDOverride is the regression test for a tier-3
// authorization bypass.
//
// The Controller checks capability, tier and PIN against cmd.DeviceID. The
// adapter then built the HA service body as {"entity_id": cmd.DeviceID}
// merged with the caller's params, so a params entry named entity_id
// silently replaced the device that was actually authorized:
//
//	{"device_id":"cover.living_room","action":"set",
//	 "params":{"position":100,"entity_id":"cover.garage_door"}}
//
// authorized a tier-2 comfort cover but operated the PIN-gated garage door.
// The command must be refused and NOTHING may be sent to Home Assistant.
func TestHAExecuteRejectsEntityIDOverride(t *testing.T) {
	m := newMockHA()
	a, _ := adapterFor(t, m, nil)

	err := a.Execute(context.Background(), iot.Command{
		DeviceID: "cover.living_room",
		Action:   "set",
		Params: map[string]interface{}{
			"position":  float64(100),
			"entity_id": "cover.garage_door",
		},
	})
	if err == nil {
		t.Fatal("expected params.entity_id naming a different entity to be refused")
	}
	if !strings.Contains(err.Error(), "entity_id") {
		t.Errorf("error = %q, want it to name the offending field", err)
	}
	if len(m.services) != 0 {
		t.Fatalf("HA received %d service calls %v — a retargeted command must never be sent",
			len(m.services), m.services)
	}
}

// TestHAExecuteEntityIDMatchIsAllowed is the positive control: an explicit
// params.entity_id that names the *same* device is redundant, not hostile,
// and the service call still targets only the authorized device.
func TestHAExecuteEntityIDMatchIsAllowed(t *testing.T) {
	m := newMockHA()
	a, _ := adapterFor(t, m, nil)

	if err := a.Execute(context.Background(), iot.Command{
		DeviceID: "cover.living_room",
		Action:   "set",
		Params: map[string]interface{}{
			"position":  float64(50),
			"entity_id": "cover.living_room",
		},
	}); err != nil {
		t.Fatalf("Execute with matching entity_id: %v", err)
	}
	if len(m.services) != 1 || m.services[0] != "cover.set_cover_position:cover.living_room" {
		t.Fatalf("services = %v, want exactly one call to the authorized cover", m.services)
	}
}

// TestHAExecuteStillForwardsServiceParams guards against over-correcting:
// legitimate service parameters must keep flowing. Alarm codes in
// particular are forwarded by design (never persisted).
func TestHAExecuteStillForwardsServiceParams(t *testing.T) {
	m := newMockHA()
	a, _ := adapterFor(t, m, nil)

	if err := a.Execute(context.Background(), iot.Command{
		DeviceID: "climate.main",
		Action:   "set",
		Params:   map[string]interface{}{"temperature": float64(21), "hvac_mode": "heat"},
	}); err != nil {
		t.Fatalf("Execute climate set: %v", err)
	}
	if err := a.Execute(context.Background(), iot.Command{
		DeviceID: "alarm_control_panel.home",
		Action:   "disarm",
		Params:   map[string]interface{}{"code": "1234"},
	}); err != nil {
		t.Fatalf("Execute alarm disarm: %v", err)
	}
	if len(m.bodies) != 2 {
		t.Fatalf("recorded %d bodies, want 2", len(m.bodies))
	}
	if got := m.bodies[0]["temperature"]; got != float64(21) {
		t.Errorf("climate body temperature = %v, want 21 (params must still be forwarded)", got)
	}
	if got := m.bodies[0]["entity_id"]; got != "climate.main" {
		t.Errorf("climate body entity_id = %v, want the authorized device", got)
	}
	if got := m.bodies[1]["code"]; got != "1234" {
		t.Errorf("alarm body code = %v, want the forwarded code", got)
	}
	if got := m.bodies[1]["entity_id"]; got != "alarm_control_panel.home" {
		t.Errorf("alarm body entity_id = %v, want the authorized device", got)
	}
}

// TestHADiscoverRejectsOversizedResponse covers the uncapped success-path
// decode: a compromised or spoofed instance could otherwise stream an
// unbounded /api/states body and exhaust Butler's memory. The error path was
// already capped at 512 bytes; the success path was not capped at all.
func TestHADiscoverRejectsOversizedResponse(t *testing.T) {
	// Valid JSON throughout: a parser error would prove nothing about the
	// missing size cap. Only a well-formed but oversized registry
	// distinguishes the two.
	var payload strings.Builder
	payload.WriteString(`[{"entity_id":"light.kitchen","state":"on","attributes":{},"last_changed":""}`)
	for i := 0; i < 120000 && payload.Len() < 8<<20; i++ {
		fmt.Fprintf(&payload, `,{"entity_id":"sensor.p%d","state":"1","attributes":{"friendly_name":"padding sensor with a reasonably long name"},"last_changed":"2026-12-13T00:00:00+00:00"}`, i)
	}
	payload.WriteString(`]`)
	body := []byte(payload.String())

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)

	a := iot.NewHomeAssistantAdapter(srv.URL, "test-token", nil)
	_, err := a.Discover(context.Background())
	if err == nil {
		t.Fatal("expected an oversized /api/states response to be rejected")
	}
	if !strings.Contains(err.Error(), "exceed") {
		t.Errorf("error = %q, want it to say the response exceeded the limit", err)
	}
}

// TestHADiscoverAcceptsNormalResponse is the positive control for the new
// response cap: an ordinary registry still parses.
func TestHADiscoverAcceptsNormalResponse(t *testing.T) {
	m := newMockHA()
	a, _ := adapterFor(t, m, nil)
	devices, err := a.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(devices) == 0 {
		t.Fatal("expected devices from the mock registry")
	}
	for _, d := range devices {
		if d.ID == "light.kitchen" {
			return
		}
	}
	t.Error("light.kitchen missing from discovery results")
}

// TestHAExecuteOverrideAcrossAllServices sweeps the service families that
// forward raw params (climate, cover, alarm, media_player) and asserts none
// of them can be retargeted.
func TestHAExecuteOverrideAcrossAllServices(t *testing.T) {
	cases := []struct {
		device string
		action string
		params map[string]interface{}
	}{
		{"climate.main", "set", map[string]interface{}{"temperature": float64(20), "entity_id": "climate.other"}},
		{"cover.living_room", "set", map[string]interface{}{"position": float64(10), "entity_id": "cover.garage_door"}},
		{"alarm_control_panel.home", "disarm", map[string]interface{}{"code": "1234", "entity_id": "alarm_control_panel.other"}},
		{"media_player.tv", "set", map[string]interface{}{"volume_level": 0.5, "entity_id": "media_player.other"}},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%s/%s", tc.device, tc.action), func(t *testing.T) {
			m := newMockHA()
			a, _ := adapterFor(t, m, nil)
			err := a.Execute(context.Background(), iot.Command{
				DeviceID: tc.device, Action: tc.action, Params: tc.params,
			})
			if err == nil {
				t.Fatal("expected the retargeted command to be refused")
			}
			if len(m.services) != 0 {
				t.Fatalf("HA received %v — must stay unsent", m.services)
			}
		})
	}
}
