package fetchurl

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/blob"
	"github.com/jixoai/keel/internal/quota"
	"github.com/jixoai/keel/internal/store"
)

var pngBytes = append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, bytes.Repeat([]byte{1, 2, 3, 4}, 16)...)

type recordingDialer struct {
	calls int64
	fn    func(ctx context.Context, network, address string) (net.Conn, error)
}

func (d *recordingDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	atomic.AddInt64(&d.calls, 1)
	if d.fn != nil {
		return d.fn(ctx, network, address)
	}
	return nil, errors.New("recording dialer: dial not allowed")
}

func (d *recordingDialer) count() int64 { return atomic.LoadInt64(&d.calls) }

func staticResolver(ip string) func(context.Context, string) ([]net.IPAddr, error) {
	return func(context.Context, string) ([]net.IPAddr, error) {
		parsed := net.ParseIP(ip)
		if parsed == nil {
			return nil, fmt.Errorf("bad test IP %q", ip)
		}
		return []net.IPAddr{{IP: parsed}}, nil
	}
}

func newRejectService(t *testing.T, resolver func(context.Context, string) ([]net.IPAddr, error)) (*Service, *recordingDialer) {
	t.Helper()
	dial := &recordingDialer{}
	svc, err := New(Options{
		Uploader: &blob.Uploader{},
		Resolver: resolver,
		Dial:     dial.DialContext,
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc, dial
}

func TestFetchRejectsDeniedAddressesWithoutDialing(t *testing.T) {
	denied := []string{
		// IPv4 special-use ranges (all stage 1 samples plus boundary peers).
		"0.1.2.3", "10.1.2.3", "100.64.1.1", "127.0.0.1", "169.254.169.254",
		"172.16.5.5", "192.0.0.5", "192.0.2.5", "192.168.1.5",
		"198.18.0.5", "198.51.100.5", "203.0.113.5", "224.0.0.5",
		"240.0.0.5", "255.255.255.255",
		// IPv6 special-use and transition forms (stage 1 table).
		"::", "::1", "fc00::1", "fd12:3456:789a::1", "fe80::1", "fec0::1",
		"2001:db8::1", "ff02::1", "64:ff9b::a00:1", "64:ff9b:1::a00:1",
		"2002:a00:1::1", "2002:808:808::1", "2001::1", "::a00:1",
		"::ffff:0:a00:1", "::ffff:127.0.0.1", "::ffff:10.0.0.1",
		// Extra transition/mapped samples beyond stage 1.
		"::ffff:192.168.1.1", "64:ff9b::7f00:1", "64:ff9b:1::a9fe:a9fe",
		"2002:a9fe:a9fe::1", "::7f00:1", "2001::2",
	}
	svc, dial := newRejectService(t, staticResolver("93.184.216.34"))
	tenant := uuid.New()
	for _, raw := range denied {
		host := raw
		if strings.Contains(raw, ":") {
			host = "[" + raw + "]"
		}
		t.Run(raw, func(t *testing.T) {
			_, err := svc.Fetch(context.Background(), tenant, "https://"+host+"/img.png")
			if !errors.Is(err, ErrBlockedAddress) {
				t.Fatalf("err = %v, want ErrBlockedAddress", err)
			}
			if got := dial.count(); got != 0 {
				t.Fatalf("dial count = %d, want 0", got)
			}
		})
	}
}

func TestFetchRejectsInvalidURLsWithoutDialing(t *testing.T) {
	svc, dial := newRejectService(t, staticResolver("93.184.216.34"))
	tenant := uuid.New()
	cases := []string{
		"",
		"http://1.1.1.1/a.png",
		"ftp://1.1.1.1/a.png",
		"https://1.1.1.1:8443/a.png",
		"https://1.1.1.1:80/a.png",
		"https://user:pass@1.1.1.1/a.png",
		"https://1.1.1.1/a.png#frag",
		"https:///a.png",
		"https://[fe80::1%25eth0]/a.png",
		"https://1.1.1.1/" + strings.Repeat("a", MaxURLLength),
		"https://1.1.1.1/a\nb",
		"https:1.1.1.1/a.png",
	}
	for _, raw := range cases {
		_, err := svc.Fetch(context.Background(), tenant, raw)
		if !errors.Is(err, ErrInvalidURL) {
			t.Fatalf("url %q err = %v, want ErrInvalidURL", raw, err)
		}
	}
	if got := dial.count(); got != 0 {
		t.Fatalf("dial count = %d, want 0", got)
	}
}

func TestFetchRejectsPrivateDNSAndMixedAnswers(t *testing.T) {
	cases := map[string]func(context.Context, string) ([]net.IPAddr, error){
		"private only": staticResolver("10.0.0.1"),
		"loopback":     staticResolver("127.0.0.1"),
		"mixed": func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}, {IP: net.ParseIP("192.168.1.1")}}, nil
		},
		"resolver error": func(context.Context, string) ([]net.IPAddr, error) {
			return nil, errors.New("dns failure")
		},
		"empty answer": func(context.Context, string) ([]net.IPAddr, error) {
			return nil, nil
		},
	}
	for name, resolver := range cases {
		t.Run(name, func(t *testing.T) {
			svc, dial := newRejectService(t, resolver)
			_, err := svc.Fetch(context.Background(), uuid.New(), "https://example.com/a.png")
			if !errors.Is(err, ErrBlockedAddress) {
				t.Fatalf("err = %v, want ErrBlockedAddress", err)
			}
			if got := dial.count(); got != 0 {
				t.Fatalf("dial count = %d, want 0", got)
			}
		})
	}
}

func TestFetchAllowsPublicAddressesToReachDial(t *testing.T) {
	cases := []struct {
		raw        string
		resolverIP string
	}{
		{"https://1.1.1.1/a.png", ""},
		{"https://8.8.8.8/a.png", ""},
		{"https://[2606:4700::1111]/a.png", ""},
		{"https://[2001:4860:4860::8888]/a.png", ""},
		{"https://example.com/a.png", "93.184.216.34"},
		{"https://example.com:443/a.png", "93.184.216.34"},
	}
	for _, tc := range cases {
		resolver := staticResolver("93.184.216.34")
		if tc.resolverIP != "" {
			resolver = staticResolver(tc.resolverIP)
		}
		svc, dial := newRejectService(t, resolver)
		_, err := svc.Fetch(context.Background(), uuid.New(), tc.raw)
		if errors.Is(err, ErrInvalidURL) || errors.Is(err, ErrBlockedAddress) {
			t.Fatalf("url %q rejected by gateway: %v", tc.raw, err)
		}
		if !errors.Is(err, ErrUpstream) {
			t.Fatalf("url %q err = %v, want ErrUpstream after dial", tc.raw, err)
		}
		if got := dial.count(); got != 1 {
			t.Fatalf("url %q: dial count = %d, want 1", tc.raw, got)
		}
	}
}

func TestDialTimeRebindRejectedWithoutDial(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	resolver := func(context.Context, string) ([]net.IPAddr, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 1 {
			return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
		}
		return []net.IPAddr{{IP: net.ParseIP("10.0.0.1")}}, nil
	}
	svc, dial := newRejectService(t, resolver)
	_, err := svc.Fetch(context.Background(), uuid.New(), "https://rebind.example/img.png")
	if !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("err = %v, want ErrBlockedAddress", err)
	}
	if dial.count() != 0 {
		t.Fatalf("dial count = %d, want 0", dial.count())
	}
	mu.Lock()
	gotCalls := calls
	mu.Unlock()
	if gotCalls < 2 {
		t.Fatalf("resolver calls = %d, want at least 2", gotCalls)
	}
}

func TestSniffMagicTable(t *testing.T) {
	cases := []struct {
		name  string
		head  []byte
		want  string
		magic string
		ok    bool
	}{
		{"png", []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, "image/png", "png", true},
		{"jpeg", []byte{0xff, 0xd8, 0xff, 0xe0}, "image/jpeg", "jpeg", true},
		{"gif87", []byte("GIF87a"), "image/gif", "gif", true},
		{"gif89", []byte("GIF89a"), "image/gif", "gif", true},
		{"webp", []byte{'R', 'I', 'F', 'F', 0, 0, 0, 0, 'W', 'E', 'B', 'P'}, "image/webp", "webp", true},
		{"mp4", []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, "video/mp4", "mp4", true},
		{"html", []byte("<html>hello</html>"), "", "", false},
		{"text", []byte("plain text"), "", "", false},
		{"short-png", []byte{0x89, 'P', 'N', 'G'}, "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			media, magic, ok := sniffMagic(tc.head)
			if ok != tc.ok || media != tc.want || magic != tc.magic {
				t.Fatalf("sniffMagic = (%q,%q,%v), want (%q,%q,%v)", media, magic, ok, tc.want, tc.magic, tc.ok)
			}
		})
	}
}

func testTLSServer(t *testing.T, handler http.Handler) (*httptest.Server, *tls.Config) {
	t.Helper()
	ts := httptest.NewTLSServer(handler)
	t.Cleanup(ts.Close)
	pool := x509.NewCertPool()
	cert := ts.Certificate()
	if cert == nil {
		t.Fatal("test TLS server has no certificate")
	}
	pool.AddCert(cert)
	return ts, &tls.Config{RootCAs: pool}
}

func dialServer(ts *httptest.Server) *recordingDialer {
	d := &net.Dialer{Timeout: 2 * time.Second}
	return &recordingDialer{fn: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return d.DialContext(ctx, network, ts.Listener.Addr().String())
	}}
}

func newBlobEnv(t *testing.T) (*store.Store, *blob.Uploader, uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control.db")
	st, err := store.Open(ctx, store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "fetch-test"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	session := uuid.New()
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	up := &blob.Uploader{Store: st, CASDir: t.TempDir(), TempDir: t.TempDir()}
	return st, up, tenant, session
}

func TestFetchRejectsRedirects(t *testing.T) {
	var requests int32
	ts, tlsCfg := testTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		http.Redirect(w, r, "https://example.com/next.png", http.StatusFound)
	}))
	dial := dialServer(ts)
	svc, err := New(Options{
		Uploader:  &blob.Uploader{},
		Resolver:  staticResolver("93.184.216.34"),
		Dial:      dial.DialContext,
		TLSConfig: tlsCfg,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Fetch(context.Background(), uuid.New(), "https://example.com/a.png")
	if !errors.Is(err, ErrRedirect) {
		t.Fatalf("err = %v, want ErrRedirect", err)
	}
	if got := atomic.LoadInt32(&requests); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
	if got := dial.count(); got != 1 {
		t.Fatalf("dial count = %d, want 1", got)
	}
}

func TestFetchEnforcesByteLimit(t *testing.T) {
	big := append(append([]byte{}, pngBytes...), bytes.Repeat([]byte{9}, 200)...)
	ts, tlsCfg := testTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		if r.URL.Path == "/chunked" {
			_, _ = w.Write(pngBytes[:8])
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			_, _ = w.Write(bytes.Repeat([]byte{9}, 200))
			return
		}
		_, _ = w.Write(big)
	}))
	dial := dialServer(ts)
	svc, err := New(Options{
		Uploader:  &blob.Uploader{},
		Resolver:  staticResolver("93.184.216.34"),
		Dial:      dial.DialContext,
		TLSConfig: tlsCfg,
		MaxBytes:  64,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/large", "/chunked"} {
		_, err := svc.Fetch(context.Background(), uuid.New(), "https://example.com"+path)
		if !errors.Is(err, ErrTooLarge) {
			t.Fatalf("%s err = %v, want ErrTooLarge", path, err)
		}
	}
}

func TestFetchTimeout(t *testing.T) {
	ts, tlsCfg := testTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(400 * time.Millisecond):
		}
	}))
	dial := dialServer(ts)
	svc, err := New(Options{
		Uploader:  &blob.Uploader{},
		Resolver:  staticResolver("93.184.216.34"),
		Dial:      dial.DialContext,
		TLSConfig: tlsCfg,
		Timeout:   40 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Fetch(context.Background(), uuid.New(), "https://example.com/slow")
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
}

func TestFetchRejectsNonImageMagicDespiteContentType(t *testing.T) {
	ts, tlsCfg := testTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = io.WriteString(w, "<html><body>not an image</body></html>")
	}))
	dial := dialServer(ts)
	svc, err := New(Options{
		Uploader:  &blob.Uploader{},
		Resolver:  staticResolver("93.184.216.34"),
		Dial:      dial.DialContext,
		TLSConfig: tlsCfg,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Fetch(context.Background(), uuid.New(), "https://example.com/page.html")
	if !errors.Is(err, ErrUnsupportedMedia) {
		t.Fatalf("err = %v, want ErrUnsupportedMedia", err)
	}
}

func TestFetchStoresBlobAndReferenceUsable(t *testing.T) {
	ctx := context.Background()
	st, up, tenant, session := newBlobEnv(t)
	ts, tlsCfg := testTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png; charset=utf-8")
		_, _ = w.Write(pngBytes)
	}))
	dial := dialServer(ts)
	svc, err := New(Options{
		Uploader:  up,
		Resolver:  staticResolver("93.184.216.34"),
		Dial:      dial.DialContext,
		TLSConfig: tlsCfg,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Fetch(ctx, tenant, "https://example.com/pic.png?v=1")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	sum := sha256.Sum256(pngBytes)
	if res.Mime != "image/png" || res.Magic != "png" || res.Size != int64(len(pngBytes)) ||
		res.SHA256 != hex.EncodeToString(sum[:]) || res.SourceURL != "https://example.com/pic.png?v=1" ||
		res.ContentType != "image/png" {
		t.Fatalf("result = %+v", res)
	}
	if res.URL != "/v1/files/"+res.FileID.String() || res.ThumbnailURL != "/v1/files/"+res.FileID.String()+"/thumbnail" {
		t.Fatalf("result urls = %+v", res)
	}
	meta, err := st.BlobMetaOf(ctx, tenant, res.FileID)
	if err != nil {
		t.Fatalf("blob meta: %v", err)
	}
	if !meta.Complete || meta.Mime != "image/png" || meta.Size != int64(len(pngBytes)) || !bytes.Equal(meta.SHA256, sum[:]) {
		t.Fatalf("meta = %+v", meta)
	}
	reader := blob.NewReaderWithCAS(st, 1, 1, up.CASDir)
	var stored bytes.Buffer
	if _, err := reader.StreamRaw(ctx, tenant, res.FileID, meta, &stored, 0, 0); err != nil {
		t.Fatalf("stream raw: %v", err)
	}
	if !bytes.Equal(stored.Bytes(), pngBytes) {
		t.Fatalf("stored bytes differ: got %d bytes", stored.Len())
	}
	if err := st.AddRef(ctx, tenant, res.FileID, session, 1); err != nil {
		t.Fatalf("add ref: %v", err)
	}
	meta, err = st.BlobMetaOf(ctx, tenant, res.FileID)
	if err != nil || meta.RefCount != 1 {
		t.Fatalf("meta after ref = %+v err=%v, want ref_count=1", meta, err)
	}
	past := time.Now().Add(-time.Hour)
	if ok, err := st.SetBlobExpiry(ctx, tenant, res.FileID, &past); err != nil || !ok {
		t.Fatalf("set expiry: ok=%v err=%v", ok, err)
	}
	swept, err := st.ReleaseExpired(ctx, 10)
	if err != nil {
		t.Fatalf("release expired: %v", err)
	}
	for _, victim := range swept {
		if victim.BlobID == res.FileID {
			t.Fatalf("referenced blob was swept: %+v", victim)
		}
	}
	other := uuid.New()
	if _, err := st.CreateTenantReport(ctx, other, "other-tenant"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BlobMetaOf(ctx, other, res.FileID); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("foreign tenant blob lookup err = %v, want ErrNoBlob", err)
	}
	second, err := svc.Fetch(ctx, tenant, "https://example.com/pic.png?v=1")
	if err != nil {
		t.Fatalf("second fetch: %v", err)
	}
	if second.FileID != res.FileID {
		t.Fatalf("dedupe fileId = %s, want %s", second.FileID, res.FileID)
	}
}

type quotaRejector struct {
	calls int32
}

func (q *quotaRejector) AdmitStorage(context.Context, uuid.UUID, int64) (int64, error) {
	atomic.AddInt32(&q.calls, 1)
	return 0, fmt.Errorf("storage quota: %w", quota.ErrStorageQuota)
}

func TestFetchQuotaRejectionPrecedesBlobWrite(t *testing.T) {
	ts, tlsCfg := testTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	q := &quotaRejector{}
	svc, err := New(Options{
		Uploader:     &blob.Uploader{},
		Resolver:     staticResolver("93.184.216.34"),
		Dial:         dialServer(ts).DialContext,
		TLSConfig:    tlsCfg,
		StorageQuota: q,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Fetch(context.Background(), uuid.New(), "https://example.com/pic.png")
	if !errors.Is(err, quota.ErrStorageQuota) {
		t.Fatalf("err = %v, want ErrStorageQuota", err)
	}
	if got := atomic.LoadInt32(&q.calls); got != 1 {
		t.Fatalf("quota calls = %d, want 1", got)
	}
}

func TestFetchRateLimitPerTenant(t *testing.T) {
	ctx := context.Background()
	_, up, tenant, _ := newBlobEnv(t)
	ts, tlsCfg := testTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	dial := dialServer(ts)
	svc, err := New(Options{
		Uploader:      up,
		Resolver:      staticResolver("93.184.216.34"),
		Dial:          dial.DialContext,
		TLSConfig:     tlsCfg,
		RatePerMinute: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Fetch(ctx, tenant, "https://example.com/pic.png"); err != nil {
		t.Fatalf("first fetch: %v", err)
	}
	if _, err := svc.Fetch(ctx, tenant, "https://example.com/pic.png"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("second fetch err = %v, want ErrRateLimited", err)
	}
	if got := dial.count(); got != 1 {
		t.Fatalf("dial count = %d, want 1", got)
	}
}

func TestFetchConcurrencyLimitPerTenant(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	dial := &recordingDialer{fn: func(ctx context.Context, network, _ string) (net.Conn, error) {
		once.Do(func() { close(started) })
		<-release
		return nil, errors.New("dial blocked")
	}}
	svc, err := New(Options{
		Uploader:               &blob.Uploader{},
		Dial:                   dial.DialContext,
		MaxConcurrentPerTenant: 1,
		RatePerMinute:          -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	tenant := uuid.New()
	errCh := make(chan error, 1)
	go func() {
		_, err := svc.Fetch(context.Background(), tenant, "https://1.1.1.1/a.png")
		errCh <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first fetch did not reach dial")
	}
	_, err = svc.Fetch(context.Background(), tenant, "https://1.1.1.1/a.png")
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("second fetch err = %v, want ErrBusy", err)
	}
	close(release)
	if err := <-errCh; !errors.Is(err, ErrUpstream) {
		t.Fatalf("first fetch err = %v, want ErrUpstream", err)
	}
	if got := dial.count(); got != 1 {
		t.Fatalf("dial count = %d, want 1", got)
	}
}

func TestRateWindowPrunesExpiredTenants(t *testing.T) {
	now := time.Unix(1000, 0)
	svc, err := New(Options{
		Uploader:               &blob.Uploader{},
		Now:                    func() time.Time { return now },
		RatePerMinute:          100,
		MaxConcurrentPerTenant: -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < rateWindowSweepThreshold+10; i++ {
		release, err := svc.acquire(uuid.New())
		if err != nil {
			t.Fatalf("acquire %d: %v", i, err)
		}
		release()
	}
	svc.mu.Lock()
	before := len(svc.rateWindow)
	svc.mu.Unlock()
	if before <= rateWindowSweepThreshold {
		t.Fatalf("rateWindow entries = %d, want > %d", before, rateWindowSweepThreshold)
	}
	now = now.Add(2 * time.Minute)
	release, err := svc.acquire(uuid.New())
	if err != nil {
		t.Fatalf("post-sweep acquire: %v", err)
	}
	release()
	svc.mu.Lock()
	after := len(svc.rateWindow)
	svc.mu.Unlock()
	if after > 1 {
		t.Fatalf("rateWindow entries after sweep = %d, want 1", after)
	}
}
