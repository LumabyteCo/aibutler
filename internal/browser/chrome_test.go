package browser_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/LumabyteCo/aibutler/internal/browser"
)

// chromeOrSkip returns a ready ChromeClient, or skips the test.
//
// These are live integration tests that launch a real headless browser.
// They are gated behind AIBUTLER_BROWSER_TESTS=1 (in addition to a
// Chrome-availability check) so they do NOT run on standard CI: GitHub
// runners DO ship Chrome, but cold browser startup there is slow and
// flaky enough to make these unreliable as gating tests. Run them
// locally with `AIBUTLER_BROWSER_TESTS=1 go test ./internal/browser/`.
func chromeOrSkip(t *testing.T) *browser.ChromeClient {
	t.Helper()
	if os.Getenv("AIBUTLER_BROWSER_TESTS") == "" {
		t.Skip("set AIBUTLER_BROWSER_TESTS=1 to run live browser integration tests")
	}
	c := browser.NewChromeClient()
	if !c.Available() {
		t.Skip("no Chrome/Chromium installed — skipping live browser test")
	}
	c.SetTimeout(30 * time.Second)
	t.Cleanup(c.Close)
	return c
}

func htmlServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestChrome_NavigateReadsTitleAndText(t *testing.T) {
	c := chromeOrSkip(t)
	srv := htmlServer(t, `<html><head><title>Widget Co</title></head>
		<body><h1>Welcome</h1><p>hello rendered world</p></body></html>`)

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	title, text, err := c.Navigate(ctx, srv.URL)
	if err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if title != "Widget Co" {
		t.Errorf("title = %q, want 'Widget Co'", title)
	}
	if !strings.Contains(text, "hello rendered world") {
		t.Errorf("text = %q, want it to contain the body copy", text)
	}
}

func TestChrome_ExecutesJavaScript(t *testing.T) {
	c := chromeOrSkip(t)
	// The paragraph is empty in static HTML; JS fills it. A static HTTP
	// fetch would miss this — proving the browser actually renders.
	srv := htmlServer(t, `<html><head><title>JS</title></head>
		<body><p id="out"></p>
		<script>document.getElementById('out').textContent = 'filled by javascript';</script>
		</body></html>`)

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	_, text, err := c.Navigate(ctx, srv.URL)
	if err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if !strings.Contains(text, "filled by javascript") {
		t.Errorf("rendered text = %q, want JS-injected content", text)
	}
}

func TestChrome_FillClickReflectsOnPage(t *testing.T) {
	c := chromeOrSkip(t)
	// Typing into the input and clicking the button copies the input's
	// value into #result via JS. Reading the page back proves fill+click
	// drove the live DOM.
	srv := htmlServer(t, `<html><head><title>Form</title></head><body>
		<input id="name" type="text">
		<button id="go" onclick="document.getElementById('result').textContent = document.getElementById('name').value">Go</button>
		<div id="result"></div>
		</body></html>`)

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	if _, _, err := c.Navigate(ctx, srv.URL); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := c.Fill(ctx, "#name", "Ada"); err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if err := c.Click(ctx, "#go"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	text, err := c.ReadText(ctx)
	if err != nil {
		t.Fatalf("ReadText: %v", err)
	}
	if !strings.Contains(text, "Ada") {
		t.Errorf("after fill+click, page text = %q, want it to contain 'Ada'", text)
	}
}

func TestChrome_ScreenshotReturnsPNG(t *testing.T) {
	c := chromeOrSkip(t)
	srv := htmlServer(t, `<html><body style="background:#fff"><h1>shot</h1></body></html>`)

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	if _, _, err := c.Navigate(ctx, srv.URL); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	png, err := c.Screenshot(ctx)
	if err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	// PNG magic number: 0x89 'P' 'N' 'G'.
	if len(png) < 8 || png[0] != 0x89 || png[1] != 'P' || png[2] != 'N' || png[3] != 'G' {
		t.Errorf("screenshot is not a PNG (len=%d, first bytes=%v)", len(png), firstBytes(png, 8))
	}
}

// TestChrome_SelectOptionSetsValue covers the migrated SetValue call: the
// <select>'s real value must change, not just its rendered text. The read
// back goes through a button so the assertion does not depend on whether
// SetValue fires a change event.
func TestChrome_SelectOptionSetsValue(t *testing.T) {
	c := chromeOrSkip(t)
	srv := htmlServer(t, `<html><head><title>Select</title></head><body>
		<select id="s">
			<option value="a" selected>Alpha</option>
			<option value="b">Beta</option>
		</select>
		<button id="show" onclick="document.getElementById('result').textContent = 'value=' + document.getElementById('s').value">Show</button>
		<div id="result"></div>
		</body></html>`)

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	if _, _, err := c.Navigate(ctx, srv.URL); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := c.SelectOption(ctx, "#s", "b"); err != nil {
		t.Fatalf("SelectOption: %v", err)
	}
	if err := c.Click(ctx, "#show"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	text, err := c.ReadText(ctx)
	if err != nil {
		t.Fatalf("ReadText: %v", err)
	}
	if !strings.Contains(text, "value=b") {
		t.Errorf("after SelectOption, page text = %q, want it to contain 'value=b'", text)
	}
}

// TestChrome_SubmitSubmitsForm covers the migrated Submit call on an input
// inside a form.
//
// chromedp's Submit calls HTMLFormElement.submit(), which deliberately does
// NOT fire the form's submit event — js/submit.js is byte-identical in
// chromedp v0.15.1 and v0.21.0, so an onsubmit-based assertion would be
// testing something that never happened. The assertion here is a real
// navigation instead: the server must receive the typed value as a query
// parameter, and the live page must end up on the submission result.
func TestChrome_SubmitSubmitsForm(t *testing.T) {
	c := chromeOrSkip(t)
	got := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/submitted" {
			select {
			case got <- r.URL.Query().Get("q"):
			default:
			}
			_, _ = w.Write([]byte(`<html><body><p>submission received</p></body></html>`))
			return
		}
		_, _ = w.Write([]byte(`<html><head><title>Submit</title></head><body>
			<form action="/submitted" method="get">
				<input id="q" name="q" type="text">
			</form>
			</body></html>`))
	}))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	if _, _, err := c.Navigate(ctx, srv.URL); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := c.Fill(ctx, "#q", "ada"); err != nil {
		t.Fatalf("Fill: %v", err)
	}
	if err := c.Submit(ctx, "#q"); err != nil {
		t.Fatalf("Submit: %v", err)
	}

	select {
	case q := <-got:
		if q != "ada" {
			t.Errorf("server received q = %q, want 'ada'", q)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("server never received the form submission")
	}

	// The submission navigates the live page; poll because the read can
	// race the navigation and briefly see an empty body.
	deadline := time.Now().Add(10 * time.Second)
	var text string
	for time.Now().Before(deadline) {
		var err error
		text, err = c.ReadText(ctx)
		if err != nil {
			t.Fatalf("ReadText after submit: %v", err)
		}
		if strings.Contains(text, "submission received") {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Errorf("after Submit, page text = %q, want the submission result page", text)
}

// TestInteractive_LiveExecution drives the real click path through the
// InteractiveClient (with a Chrome backend attached), confirming the
// validation pre-checks and live execution compose.
func TestInteractive_LiveExecution(t *testing.T) {
	c := chromeOrSkip(t)
	srv := htmlServer(t, `<html><head><title>Live</title></head><body>
		<button id="b" onclick="document.title='clicked'">B</button>
		</body></html>`)

	ic := browser.NewInteractiveClient()
	ic.SetChrome(c)

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	res, err := ic.Click(ctx, srv.URL, "#b")
	if err != nil {
		t.Fatalf("Click: %v", err)
	}
	// Live mode returns "Clicked ..." (not the "Action: click ..." stub).
	if !strings.HasPrefix(res, "Clicked ") {
		t.Errorf("live click result = %q, want it to start with 'Clicked '", res)
	}
}

// TestChrome_RenderTextViaClient covers the HTTP Client's RenderText path
// (used by the browser.read_page tool) with a Chrome backend attached.
func TestChrome_RenderTextViaClient(t *testing.T) {
	c := chromeOrSkip(t)
	srv := htmlServer(t, `<html><head><title>Read</title></head><body><p>render me</p></body></html>`)

	client := browser.NewClient()
	client.SetChrome(c)

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	title, text, err := client.RenderText(ctx, srv.URL)
	if err != nil {
		t.Fatalf("RenderText: %v", err)
	}
	if title != "Read" || !strings.Contains(text, "render me") {
		t.Errorf("RenderText = (%q, %q), want title 'Read' + body 'render me'", title, text)
	}
}

func firstBytes(b []byte, n int) []byte {
	if len(b) < n {
		return b
	}
	return b[:n]
}
