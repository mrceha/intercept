// Package proxy implements an HTTP/HTTPS intercepting proxy that captures
// all request/response pairs flowing through it. For HTTPS, it performs
// dynamic TLS certificate generation (MITM) using a locally-trusted CA.
package proxy

import (
	"bufio"
	"crypto/tls"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/mrceha/intercept/internal/store"
)

// Proxy is an HTTP/HTTPS intercepting proxy server.
type Proxy struct {
	addr    string
	store   *store.Store
	ca      *CertAuthority
	server  *http.Server
}

// New creates a new proxy instance. It generates a CA certificate on first run
// and stores it for reuse across sessions.
func New(addr string, s *store.Store) (*Proxy, error) {
	ca, err := NewCertAuthority()
	if err != nil {
		return nil, err
	}

	p := &Proxy{
		addr:  addr,
		store: s,
		ca:    ca,
	}

	p.server = &http.Server{
		Addr:    addr,
		Handler: p,
	}

	return p, nil
}

// ListenAndServe starts the proxy server.
func (p *Proxy) ListenAndServe() error {
	return p.server.ListenAndServe()
}

// ServeHTTP handles both regular HTTP requests and CONNECT tunnels for HTTPS.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.handleConnect(w, r)
		return
	}
	p.handleHTTP(w, r)
}

// handleHTTP proxies a standard HTTP request and records it.
func (p *Proxy) handleHTTP(w http.ResponseWriter, r *http.Request) {
	// Build the outgoing request
	targetURL := r.URL.String()
	if !strings.HasPrefix(targetURL, "http") {
		targetURL = "http://" + r.Host + r.URL.RequestURI()
	}

	outReq, err := http.NewRequestWithContext(r.Context(), r.Method, targetURL, r.Body)
	if err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	// Copy headers (skip hop-by-hop)
	copyHeaders(outReq.Header, r.Header)
	outReq.Header.Del("Proxy-Connection")

	client := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	resp, err := client.Do(outReq)
	if err != nil {
		http.Error(w, "Upstream error: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024)) // 2MB cap

	// Record the exchange
	p.store.Add(store.Entry{
		Method:     r.Method,
		URL:        targetURL,
		Host:       r.Host,
		ReqHeaders: flattenHeaders(r.Header),
		StatusCode: resp.StatusCode,
		ResHeaders: flattenHeaders(resp.Header),
		ResBody:    string(body),
		ResSize:    len(body),
		Timestamp:  time.Now(),
		Protocol:   "HTTP",
	})

	// Forward response to client
	copyHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	w.Write(body)
}

// handleConnect intercepts HTTPS CONNECT tunnels via MITM.
func (p *Proxy) handleConnect(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	if !strings.Contains(host, ":") {
		host += ":443"
	}
	hostname := strings.Split(host, ":")[0]

	// Hijack the connection
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "Hijacking not supported", http.StatusInternalServerError)
		return
	}

	clientConn, _, err := hijacker.Hijack()
	if err != nil {
		log.Printf("[proxy] hijack error: %v", err)
		return
	}

	// Tell the client the tunnel is established
	clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))

	// Generate a TLS certificate for this hostname
	tlsCert, err := p.ca.GenerateCert(hostname)
	if err != nil {
		log.Printf("[proxy] cert generation failed for %s: %v", hostname, err)
		clientConn.Close()
		return
	}

	// Wrap the client connection with TLS (we act as the server)
	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{*tlsCert},
	}
	tlsConn := tls.Server(clientConn, tlsConfig)
	if err := tlsConn.Handshake(); err != nil {
		log.Printf("[proxy] TLS handshake failed for %s: %v", hostname, err)
		clientConn.Close()
		return
	}
	defer tlsConn.Close()

	// Read the decrypted HTTP request from the client
	reader := bufio.NewReader(tlsConn)
	for {
		req, err := http.ReadRequest(reader)
		if err != nil {
			return // Connection closed or error
		}

		targetURL := "https://" + hostname + req.URL.RequestURI()

		// Forward to the real server
		outReq, err := http.NewRequest(req.Method, targetURL, req.Body)
		if err != nil {
			return
		}
		copyHeaders(outReq.Header, req.Header)
		outReq.Host = hostname

		client := &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
			},
			CheckRedirect: func(r *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}

		resp, err := client.Do(outReq)
		if err != nil {
			writeHTTPError(tlsConn, "Bad Gateway")
			return
		}

		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
		resp.Body.Close()

		// Record the exchange
		p.store.Add(store.Entry{
			Method:     req.Method,
			URL:        targetURL,
			Host:       hostname,
			ReqHeaders: flattenHeaders(req.Header),
			StatusCode: resp.StatusCode,
			ResHeaders: flattenHeaders(resp.Header),
			ResBody:    string(body),
			ResSize:    len(body),
			Timestamp:  time.Now(),
			Protocol:   "HTTPS",
		})

		// Write response back to the client through TLS
		resp.Body = io.NopCloser(strings.NewReader(string(body)))
		resp.Write(tlsConn)
	}
}

// -- Helpers ------------------------------------------------------------------

func copyHeaders(dst, src http.Header) {
	hopByHop := map[string]bool{
		"Connection": true, "Keep-Alive": true, "Proxy-Authenticate": true,
		"Proxy-Authorization": true, "Te": true, "Trailers": true,
		"Transfer-Encoding": true, "Upgrade": true,
	}
	for k, vv := range src {
		if hopByHop[k] {
			continue
		}
		for _, v := range vv {
			dst.Add(k, v)
		}
	}
}

func flattenHeaders(h http.Header) map[string]string {
	flat := make(map[string]string, len(h))
	for k, vv := range h {
		flat[k] = strings.Join(vv, "; ")
	}
	return flat
}

func writeHTTPError(conn net.Conn, msg string) {
	resp := "HTTP/1.1 502 Bad Gateway\r\nContent-Length: " +
		string(rune(len(msg))) + "\r\n\r\n" + msg
	conn.Write([]byte(resp))
}
