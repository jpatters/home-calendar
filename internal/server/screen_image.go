package server

import (
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"code.dny.dev/ssrf"
)

const (
	// maxScreenImage bounds an image proxied for a card.
	maxScreenImage = 5 << 20
	// maxImageRedirects is how many redirects an image fetch follows.
	maxImageRedirects = 3
	imageTimeout      = 5 * time.Second
	imageUserAgent    = "home-calendar"
)

// screenImageTypes are the raster formats a card's image may be.
var screenImageTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/gif":  true,
	"image/webp": true,
	"image/avif": true,
}

var errImageScheme = errors.New("not a web address")

// defaultImageGuard is what a card's image may be fetched from: TCP on ports
// 80 and 443 to global addresses only, refusing every IANA special-purpose
// range (loopback, private, CGNAT, NAT64, 6to4, link-local, ULA, multicast
// and the rest), so nothing on this machine or its networks is reachable.
var defaultImageGuard = ssrf.New()

// newImageClient fetches images for cards. guard checks the address actually
// dialled, for the first request and every redirect, so a name resolving to
// a refused address is refused too. Proxies from the environment are not
// used, as they would be dialled instead.
func newImageClient(guard *ssrf.Guardian) *http.Client {
	dialer := &net.Dialer{Timeout: imageTimeout, Control: guard.Safe}
	return &http.Client{
		Timeout:   imageTimeout,
		Transport: &http.Transport{DialContext: dialer.DialContext, ForceAttemptHTTP2: true},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if !webAddress(req.URL) {
				return errImageScheme
			}
			if len(via) > maxImageRedirects {
				return fmt.Errorf("more than %d redirects", maxImageRedirects)
			}
			return nil
		},
	}
}

// refusedAddress reports whether err is the guard refusing to dial.
func refusedAddress(err error) bool {
	return errors.Is(err, ssrf.ErrProhibitedIP) || errors.Is(err, ssrf.ErrProhibitedPort) ||
		errors.Is(err, ssrf.ErrProhibitedNetwork) || errors.Is(err, ssrf.ErrInvalidHostPort)
}

func webAddress(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.Hostname() != ""
}

// handleScreenImage proxies an image a card shows, so the display only ever
// loads images from this server and only raster images reach it.
func (s *Server) handleScreenImage(w http.ResponseWriter, r *http.Request) {
	u, err := url.Parse(r.URL.Query().Get("url"))
	if err != nil || !webAddress(u) {
		writeError(w, http.StatusBadRequest, "That isn't a web address for an image.")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u.String(), nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, "That isn't a web address for an image.")
		return
	}
	req.Header.Set("User-Agent", imageUserAgent)
	req.Header.Set("Accept", "image/*")
	resp, err := s.imageClient.Do(req)
	switch {
	case refusedAddress(err):
		writeError(w, http.StatusForbidden, "Images can't come from this network.")
		return
	case errors.Is(err, errImageScheme):
		writeError(w, http.StatusBadRequest, "That isn't a web address for an image.")
		return
	case err != nil:
		log.Printf("screen image: %v", err)
		writeError(w, http.StatusBadGateway, "That image couldn't be fetched.")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeError(w, http.StatusBadGateway, "That image couldn't be fetched.")
		return
	}
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || !screenImageTypes[media] {
		writeError(w, http.StatusBadGateway, "That isn't an image that can be shown.")
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxScreenImage+1))
	if err != nil {
		log.Printf("screen image: %v", err)
		writeError(w, http.StatusBadGateway, "That image couldn't be fetched.")
		return
	}
	if len(body) > maxScreenImage {
		writeError(w, http.StatusBadGateway, "That image is too big to show.")
		return
	}
	w.Header().Set("Content-Type", media)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.Header().Set("Cache-Control", "max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Write(body)
}
