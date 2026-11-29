package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"code.dny.dev/ssrf"
)

// pngBytes is the start of a PNG, enough to stand for one.
var pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

// imageApp is the server with every widget off. Unless defaultGuard is set,
// its image proxy may reach loopback addresses (where the httptest servers
// are) but nothing else that isn't public.
func imageApp(t *testing.T, defaultGuard bool) *httptest.Server {
	t.Helper()
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	return startAppWith(t, t.TempDir(), false, "", func(o *Options) {
		if !defaultGuard {
			o.imageGuard = ssrf.New(ssrf.WithAnyPort(),
				ssrf.WithAllowedV4Prefixes(netip.MustParsePrefix("127.0.0.0/8")),
				ssrf.WithAllowedV6Prefixes(netip.MustParsePrefix("::1/128")))
		}
	})
}

type imageReply struct {
	status int
	header http.Header
	body   []byte
}

func getImage(t *testing.T, app *httptest.Server, imageURL string) imageReply {
	t.Helper()
	resp, err := http.Get(app.URL + "/api/screen/image?url=" + url.QueryEscape(imageURL))
	if err != nil {
		t.Fatalf("GET image: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return imageReply{resp.StatusCode, resp.Header, body}
}

func (r imageReply) wantError(t *testing.T, status int) {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if r.status != status || json.Unmarshal(r.body, &body) != nil || body.Error == "" {
		t.Errorf("reply = %d %s, want %d with an error", r.status, r.body, status)
	}
}

// upstream serves body as contentType at every path.
func upstream(t *testing.T, contentType string, body []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestScreenImageServesTheUpstreamImage(t *testing.T) {
	var userAgent string
	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userAgent = r.UserAgent()
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngBytes)
	}))
	t.Cleanup(img.Close)
	app := imageApp(t, false)

	got := getImage(t, app, img.URL+"/cake.png")

	if got.status != http.StatusOK || !bytes.Equal(got.body, pngBytes) {
		t.Fatalf("reply = %d %q, want the image", got.status, got.body)
	}
	if ct := got.header.Get("Content-Type"); ct != "image/png" {
		t.Errorf("Content-Type = %q, want the upstream's", ct)
	}
	if got.header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got.header.Get("X-Content-Type-Options"))
	}
	if csp := got.header.Get("Content-Security-Policy"); csp != "default-src 'none'; sandbox" {
		t.Errorf("Content-Security-Policy = %q, want default-src 'none'; sandbox", csp)
	}
	if cc := got.header.Get("Cache-Control"); cc != "max-age=3600" {
		t.Errorf("Cache-Control = %q, want max-age=3600", cc)
	}
	if strings.Contains(userAgent, "Go-http-client") || userAgent == "" {
		t.Errorf("User-Agent = %q, want the app's own generic one", userAgent)
	}
}

func TestScreenImageRefusesLoopbackAndPrivateAddressesByDefault(t *testing.T) {
	img := upstream(t, "image/png", pngBytes)
	addr := img.Listener.Addr().String()
	port := addr[strings.LastIndex(addr, ":")+1:]
	app := imageApp(t, true)

	for _, u := range []string{
		img.URL + "/cake.png",
		"http://localhost:" + port + "/cake.png",
		"http://[::1]:" + port + "/cake.png",
		"http://10.0.0.1/cake.png",
		"http://192.168.1.10/cake.png",
		"http://169.254.169.254/latest/meta-data",
		"http://0.0.0.0:" + port + "/cake.png",
		"http://[::ffff:127.0.0.1]:" + port + "/cake.png",
	} {
		t.Run(u, func(t *testing.T) {
			getImage(t, app, u).wantError(t, http.StatusForbidden)
		})
	}
}

func TestTheDefaultImageGuardAllowsOnlyGlobalAddresses(t *testing.T) {
	for _, a := range []string{
		"100.64.0.1", "100.100.100.100", "64:ff9b::7f00:1", "2002:7f00:1::1", "::127.0.0.1",
		"0.1.2.3", "198.18.0.1", "240.0.0.1", "255.255.255.255", "192.0.0.1", "fd00::1",
		"ff02::1", "::ffff:127.0.0.1", "169.254.169.254", "10.0.0.1", "127.0.0.1",
	} {
		if defaultImageGuard.SafeAddr(netip.MustParseAddr(a)) == nil {
			t.Errorf("%s is allowed, want it refused", a)
		}
	}
	for _, a := range []string{"93.184.215.14", "2606:4700::1"} {
		if err := defaultImageGuard.SafeAddr(netip.MustParseAddr(a)); err != nil {
			t.Errorf("%s is refused (%v), want it allowed", a, err)
		}
	}
	if defaultImageGuard.SafeAddrPort(netip.MustParseAddrPort("93.184.215.14:8080")) == nil {
		t.Error("a public address on port 8080 is allowed, want only ports 80 and 443")
	}
}

func TestScreenImageIgnoresProxiesFromTheEnvironment(t *testing.T) {
	proxied := false
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied = true
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngBytes)
	}))
	t.Cleanup(proxy.Close)
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("http_proxy", proxy.URL)
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	app := imageApp(t, false)

	getImage(t, app, "http://cake.invalid/cake.png").wantError(t, http.StatusBadGateway)
	if proxied {
		t.Error("the image was fetched through HTTP_PROXY")
	}
}

func TestScreenImageRefusesURLsThatArentWebAddresses(t *testing.T) {
	app := imageApp(t, false)

	for _, u := range []string{"", "file:///etc/passwd", "ftp://example.com/cake.png", "javascript:alert(1)", "/relative/cake.png", "http:///cake.png"} {
		t.Run(u, func(t *testing.T) {
			getImage(t, app, u).wantError(t, http.StatusBadRequest)
		})
	}
}

func TestScreenImageRefusesWhatIsntARasterImage(t *testing.T) {
	app := imageApp(t, false)

	for _, ct := range []string{
		"text/html", "image/svg+xml", "image/svg+xml; charset=utf-8", "application/octet-stream",
		"image/bmp", "image/x-icon", "image/vnd.microsoft.icon", "image/tiff", "image/", "",
	} {
		t.Run(ct, func(t *testing.T) {
			getImage(t, app, upstream(t, ct, []byte("<svg/>")).URL).wantError(t, http.StatusBadGateway)
		})
	}
}

func TestScreenImageServesEachRasterFormatADisplayShows(t *testing.T) {
	app := imageApp(t, false)

	for _, ct := range []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "IMAGE/PNG", "image/jpeg; charset=binary"} {
		t.Run(ct, func(t *testing.T) {
			got := getImage(t, app, upstream(t, ct, pngBytes).URL)
			if got.status != http.StatusOK || !bytes.Equal(got.body, pngBytes) {
				t.Errorf("reply = %d %q, want the image", got.status, got.body)
			}
		})
	}
}

func TestScreenImageRefusesImagesOver5MB(t *testing.T) {
	app := imageApp(t, false)
	big := bytes.Repeat([]byte{0}, 5<<20+1)
	chunked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		for i := 0; i < len(big); i += 64 << 10 {
			w.Write(big[i:min(i+64<<10, len(big))])
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(chunked.Close)

	getImage(t, app, upstream(t, "image/jpeg", big).URL).wantError(t, http.StatusBadGateway)
	getImage(t, app, chunked.URL).wantError(t, http.StatusBadGateway)
	if got := getImage(t, app, upstream(t, "image/jpeg", big[:5<<20]).URL); got.status != http.StatusOK || len(got.body) != 5<<20 {
		t.Errorf("a 5 MB image = %d with %d bytes, want it served", got.status, len(got.body))
	}
}

func TestScreenImageRefusesAFailedUpstream(t *testing.T) {
	missing := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(missing.Close)
	app := imageApp(t, false)

	getImage(t, app, missing.URL+"/cake.png").wantError(t, http.StatusBadGateway)
}

func TestScreenImageFollowsRedirectsOnlyToAllowedAddresses(t *testing.T) {
	img := upstream(t, "image/png", pngBytes)
	redirect := func(to string) string {
		srv := httptest.NewServer(http.RedirectHandler(to, http.StatusFound))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	app := imageApp(t, false)

	if got := getImage(t, app, redirect(img.URL+"/cake.png")); got.status != http.StatusOK || !bytes.Equal(got.body, pngBytes) {
		t.Errorf("redirect to an allowed address = %d %q, want the image", got.status, got.body)
	}
	getImage(t, app, redirect("http://10.0.0.1/cake.png")).wantError(t, http.StatusForbidden)
	getImage(t, app, redirect("file:///etc/passwd")).wantError(t, http.StatusBadRequest)

	chain := img.URL + "/cake.png"
	for range 4 {
		chain = redirect(chain)
	}
	getImage(t, app, chain).wantError(t, http.StatusBadGateway)
	if got := getImage(t, app, redirect(redirect(redirect(img.URL+"/cake.png")))); got.status != http.StatusOK {
		t.Errorf("three redirects = %d %s, want the image", got.status, got.body)
	}
}
