package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// HTTPTransport speaks MCP Streamable HTTP: JSON-RPC 2.0 over POST, with
// responses either as application/json or as an SSE stream
// (text/event-stream), an Mcp-Session-Id header for stateful servers, and an
// MCP-Protocol-Version header on follow-up requests.
//
// This is the transport ClarifyPrompt serves with
// CLARIFYPROMPT_TRANSPORT=streamable-http (and the direction MCP hosts are
// moving toward: one endpoint, bearer auth, Host/Origin guard on the server).
type HTTPTransport struct {
	endpoint string
	client   *http.Client

	customHeaders map[string]string

	mu              sync.Mutex
	sessionID       string
	protocolVersion string
	closed          bool
	handler         Handlers
	lastEventID     string

	streamOnce   sync.Once
	streamCancel context.CancelFunc
	streamWG     sync.WaitGroup
}

// NewHTTPTransport creates a Streamable HTTP transport for endpoint. headers
// are sent on every request (e.g. Authorization). A nil client uses a client
// with no overall timeout — request contexts bound each call, which matters
// for long-running tools streamed over SSE.
func NewHTTPTransport(endpoint string, headers map[string]string, client *http.Client) (*HTTPTransport, error) {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("mcp: invalid HTTP endpoint %q", endpoint)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("mcp: HTTP endpoint %q must use http or https", endpoint)
	}
	if client == nil {
		client = &http.Client{Timeout: 0}
	}
	copied := make(map[string]string, len(headers))
	for k, v := range headers {
		copied[k] = v
	}
	return &HTTPTransport{endpoint: u.String(), client: client, customHeaders: copied}, nil
}

// SetHandlers installs hooks for peer-initiated traffic arriving on an SSE
// response stream.
func (t *HTTPTransport) SetHandlers(h Handlers) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.handler = h
}

// SetProtocolVersion sets the MCP-Protocol-Version header sent on subsequent
// requests. The client calls it after initialize negotiation.
//
// It also opens the optional server→client SSE stream (HTTP GET, Accept:
// text/event-stream) once the session is established, so out-of-band
// notifications and requests (tools/list_changed, task status, server-side
// pings) arrive even when no POST stream is open. A server that answers 405
// (or 4xx) simply does not offer one; that is not an error.
func (t *HTTPTransport) SetProtocolVersion(v string) {
	t.mu.Lock()
	t.protocolVersion = v
	t.mu.Unlock()
	if v == "" {
		return
	}
	t.streamOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		t.mu.Lock()
		t.streamCancel = cancel
		t.mu.Unlock()
		t.streamWG.Add(1)
		go func() {
			defer t.streamWG.Done()
			t.eventStreamLoop(ctx)
		}()
	})
}

func (t *HTTPTransport) getLastEventID() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastEventID
}

func (t *HTTPTransport) setLastEventID(id string) {
	if id == "" {
		return
	}
	t.mu.Lock()
	t.lastEventID = id
	t.mu.Unlock()
}

// eventStreamLoop maintains the GET SSE stream, reconnecting with
// Last-Event-ID and respecting the server's retry hint (2025-11-25 polling
// semantics). It exits quietly when the server does not offer a stream.
func (t *HTTPTransport) eventStreamLoop(ctx context.Context) {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		session, protocol, custom, closed := t.headers()
		if closed {
			return
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.endpoint, nil)
		if err != nil {
			return
		}
		req.Header.Set("Accept", "text/event-stream")
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		if protocol != "" {
			req.Header.Set("MCP-Protocol-Version", protocol)
		}
		if id := t.getLastEventID(); id != "" {
			req.Header.Set("Last-Event-ID", id)
		}
		for k, v := range custom {
			req.Header.Set(k, v)
		}

		resp, err := t.client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if !httpSleepCtx(ctx, backoff) {
				return
			}
			continue
		}
		switch resp.StatusCode {
		case http.StatusOK:
			// Stream open; read until the server closes it.
		case http.StatusMethodNotAllowed, http.StatusNotFound, http.StatusUnauthorized,
			http.StatusForbidden, http.StatusBadRequest:
			resp.Body.Close()
			return // no GET stream offered (normal for many servers)
		default:
			resp.Body.Close()
			if !httpSleepCtx(ctx, backoff) {
				return
			}
			continue
		}

		retry, _ := t.consumeEventStream(ctx, resp.Body)
		resp.Body.Close()
		if ctx.Err() != nil {
			return
		}
		wait := retry
		if wait <= 0 {
			wait = backoff
		}
		if wait > 30*time.Second {
			wait = 30 * time.Second
		}
		if !httpSleepCtx(ctx, wait) {
			return
		}
	}
}

// consumeEventStream reads SSE events from the GET stream, dispatching
// notifications and answering server→client requests. It returns the retry
// hint (if any) and the last event id seen (for Last-Event-ID resumption).
func (t *HTTPTransport) consumeEventStream(ctx context.Context, r io.Reader) (retry time.Duration, lastID string) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	var dataLines []string
	eventID := ""
	flush := func() {
		if len(dataLines) == 0 {
			return
		}
		payload := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]
		if payload == "[DONE]" {
			return
		}
		trimmed := []byte(strings.TrimSpace(payload))
		if len(trimmed) > 0 && trimmed[0] == '[' {
			var batch []json.RawMessage
			if err := json.Unmarshal(trimmed, &batch); err == nil {
				for _, raw := range batch {
					t.handleEnvelope(ctx, raw, -1)
				}
				if eventID != "" {
					t.setLastEventID(eventID)
					lastID = eventID
				}
				return
			}
		}
		t.handleEnvelope(ctx, trimmed, -1)
		if eventID != "" {
			t.setLastEventID(eventID)
			lastID = eventID
		}
	}

	for scanner.Scan() {
		if ctx.Err() != nil {
			return retry, lastID
		}
		line := scanner.Text()
		switch {
		case line == "":
			flush()
		case strings.HasPrefix(line, ":"):
			// comment / keep-alive
		case strings.HasPrefix(line, "data:"):
			v := strings.TrimPrefix(line, "data:")
			v = strings.TrimPrefix(v, " ")
			dataLines = append(dataLines, v)
		case strings.HasPrefix(line, "id:"):
			eventID = strings.TrimSpace(strings.TrimPrefix(line, "id:"))
		case strings.HasPrefix(line, "retry:"):
			if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "retry:"))); err == nil && n >= 0 {
				retry = time.Duration(n) * time.Millisecond
			}
		}
	}
	flush()
	return retry, lastID
}

func httpSleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (t *HTTPTransport) getSession() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.sessionID
}

func (t *HTTPTransport) setSession(id string) {
	if id == "" {
		return
	}
	t.mu.Lock()
	t.sessionID = id
	t.mu.Unlock()
}

func (t *HTTPTransport) headers() (session, protocol string, custom map[string]string, closed bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	custom = make(map[string]string, len(t.customHeaders))
	for k, v := range t.customHeaders {
		custom[k] = v
	}
	return t.sessionID, t.protocolVersion, custom, t.closed
}

// Send POSTs one JSON-RPC request and waits for its response, which may arrive
// as a single JSON document or as an SSE stream carrying progress
// notifications, server→client requests, and finally the response.
func (t *HTTPTransport) Send(ctx context.Context, req JSONRPCRequest) (JSONRPCResponse, error) {
	data, err := json.Marshal(req)
	if err != nil {
		return JSONRPCResponse{}, fmt.Errorf("mcp: marshal request: %w", err)
	}
	resp, err := t.post(ctx, data, "application/json, text/event-stream")
	if err != nil {
		return JSONRPCResponse{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		// The server forgot the session (restart/expiry). Make the client
		// reconnect rather than keep posting to a dead session.
		t.mu.Lock()
		t.sessionID = ""
		t.mu.Unlock()
		return JSONRPCResponse{}, fmt.Errorf("mcp: HTTP session expired (status %d): %w", resp.StatusCode, ErrTransportClosed)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return JSONRPCResponse{}, fmt.Errorf("mcp: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	t.setSession(resp.Header.Get("Mcp-Session-Id"))

	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if mediaType == "text/event-stream" {
		return t.readSSEResponse(ctx, resp.Body, req.ID)
	}
	if resp.StatusCode == http.StatusAccepted {
		return JSONRPCResponse{}, fmt.Errorf("mcp: HTTP 202 with no response body")
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, DefaultHTTPResponseLimit))
	if err != nil {
		return JSONRPCResponse{}, fmt.Errorf("mcp: read HTTP response: %w", err)
	}
	return t.handleJSONBody(ctx, body, req.ID)
}

// DefaultHTTPResponseLimit caps a non-streaming response body (8 MiB).
const DefaultHTTPResponseLimit = 8 << 20

func (t *HTTPTransport) handleJSONBody(ctx context.Context, body []byte, wantID int) (JSONRPCResponse, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return JSONRPCResponse{}, fmt.Errorf("mcp: empty HTTP response")
	}
	if trimmed[0] == '[' {
		var batch []json.RawMessage
		if err := json.Unmarshal(trimmed, &batch); err != nil {
			return JSONRPCResponse{}, fmt.Errorf("mcp: decode batch: %w", err)
		}
		for _, raw := range batch {
			if r, ok := t.handleEnvelope(ctx, raw, wantID); ok {
				return r, nil
			}
		}
		return JSONRPCResponse{}, fmt.Errorf("mcp: response id %d not in batch", wantID)
	}
	r, ok := t.handleEnvelope(ctx, trimmed, wantID)
	if !ok {
		return JSONRPCResponse{}, fmt.Errorf("mcp: HTTP response did not contain a reply to id %d", wantID)
	}
	return r, nil
}

// readSSEResponse consumes an SSE stream until the response matching wantID
// arrives. Notifications and server→client requests interleaved on the stream
// are dispatched on the way.
func (t *HTTPTransport) readSSEResponse(ctx context.Context, r io.Reader, wantID int) (JSONRPCResponse, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	var dataLines []string
	flush := func() (JSONRPCResponse, bool, error) {
		if len(dataLines) == 0 {
			return JSONRPCResponse{}, false, nil
		}
		payload := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]
		if payload == "[DONE]" {
			return JSONRPCResponse{}, false, nil
		}
		// A single event can carry a batch; handle both shapes.
		trimmed := []byte(strings.TrimSpace(payload))
		if len(trimmed) > 0 && trimmed[0] == '[' {
			var batch []json.RawMessage
			if err := json.Unmarshal(trimmed, &batch); err == nil {
				for _, raw := range batch {
					if r, ok := t.handleEnvelope(ctx, raw, wantID); ok {
						return r, true, nil
					}
				}
				return JSONRPCResponse{}, false, nil
			}
		}
		if r, ok := t.handleEnvelope(ctx, trimmed, wantID); ok {
			return r, true, nil
		}
		return JSONRPCResponse{}, false, nil
	}

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return JSONRPCResponse{}, fmt.Errorf("mcp: request cancelled: %w", err)
		}
		line := scanner.Text()
		switch {
		case line == "":
			if r, ok, err := flush(); err != nil {
				return JSONRPCResponse{}, err
			} else if ok {
				return r, nil
			}
		case strings.HasPrefix(line, ":"):
			// SSE comment / keep-alive.
		case strings.HasPrefix(line, "data:"):
			v := strings.TrimPrefix(line, "data:")
			v = strings.TrimPrefix(v, " ")
			dataLines = append(dataLines, v)
		default:
			// event:, id:, retry: lines are not needed for JSON-RPC.
		}
	}
	if err := scanner.Err(); err != nil {
		return JSONRPCResponse{}, fmt.Errorf("mcp: read SSE stream: %w", err)
	}
	// Stream ended without a trailing blank line: try the pending event.
	if r, ok, err := flush(); err != nil {
		return JSONRPCResponse{}, err
	} else if ok {
		return r, nil
	}
	return JSONRPCResponse{}, fmt.Errorf("mcp: SSE stream ended without a response for id %d", wantID)
}

// handleEnvelope routes one JSON-RPC message: it returns (response, true) for
// our reply, dispatches notifications, and answers server→client requests.
func (t *HTTPTransport) handleEnvelope(ctx context.Context, raw []byte, wantID int) (JSONRPCResponse, bool) {
	var env rpcEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return JSONRPCResponse{}, false
	}
	t.mu.Lock()
	h := t.handler
	t.mu.Unlock()

	switch {
	case env.Method != "" && env.hasID():
		go t.answerServerRequest(ctx, h, env)
		return JSONRPCResponse{}, false
	case env.Method != "":
		if h.OnNotification != nil {
			h.OnNotification(env.Method, env.Params)
		}
		return JSONRPCResponse{}, false
	case env.hasID():
		id, ok := env.intID()
		if !ok || id != wantID {
			return JSONRPCResponse{}, false
		}
		return JSONRPCResponse{JSONRPC: env.JSONRPC, ID: id, Result: env.Result, Error: env.Error}, true
	}
	return JSONRPCResponse{}, false
}

// answerServerRequest answers a server→client request found on an SSE stream
// by POSTing the JSON-RPC response back to the endpoint.
func (t *HTTPTransport) answerServerRequest(ctx context.Context, h Handlers, env rpcEnvelope) {
	resp := rawResponse{JSONRPC: "2.0", ID: env.ID}
	if h.OnRequest == nil {
		resp.Error = &JSONRPCError{Code: ErrCodeMethodNotFound, Message: "method not supported by client: " + env.Method}
	} else if result, rpcErr := h.OnRequest(env.Method, env.Params); rpcErr != nil {
		resp.Error = rpcErr
	} else {
		encoded, err := json.Marshal(result)
		if err != nil {
			resp.Error = &JSONRPCError{Code: ErrCodeInternalError, Message: "marshal result: " + err.Error()}
		} else {
			resp.Result = encoded
		}
	}
	data, err := json.Marshal(resp)
	if err != nil {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	r, err := t.post(rctx, data, "application/json, text/event-stream")
	if err == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 64*1024))
		r.Body.Close()
	}
}

// Notify POSTs a JSON-RPC notification (expected 202/200/204).
func (t *HTTPTransport) Notify(ctx context.Context, method string, params interface{}) error {
	data, err := json.Marshal(JSONRPCNotification{JSONRPC: "2.0", Method: method, Params: params})
	if err != nil {
		return fmt.Errorf("mcp: marshal notification: %w", err)
	}
	resp, err := t.post(ctx, data, "application/json, text/event-stream")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("mcp: HTTP notification %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	t.setSession(resp.Header.Get("Mcp-Session-Id"))
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	return nil
}

func (t *HTTPTransport) post(ctx context.Context, data []byte, accept string) (*http.Response, error) {
	session, protocol, custom, closed := t.headers()
	if closed {
		return nil, ErrTransportClosed
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", accept)
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	if protocol != "" {
		req.Header.Set("MCP-Protocol-Version", protocol)
	}
	for k, v := range custom {
		req.Header.Set(k, v)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("mcp: HTTP request: %w", err)
	}
	return resp, nil
}

// Close ends the session (best-effort DELETE) and marks the transport closed.
func (t *HTTPTransport) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	session := t.sessionID
	t.sessionID = ""
	cancel := t.streamCancel
	t.streamCancel = nil
	custom := make(map[string]string, len(t.customHeaders))
	for k, v := range t.customHeaders {
		custom[k] = v
	}
	protocol := t.protocolVersion
	t.mu.Unlock()

	if cancel != nil {
		cancel()
		t.streamWG.Wait()
	}
	if session == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, t.endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Mcp-Session-Id", session)
	if protocol != "" {
		req.Header.Set("MCP-Protocol-Version", protocol)
	}
	for k, v := range custom {
		req.Header.Set(k, v)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return nil // best effort
	}
	resp.Body.Close()
	return nil
}
