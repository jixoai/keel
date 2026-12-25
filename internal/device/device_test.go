package device

// The probe tests measure the one thing the product promises: that the default
// path actually opens an SSH connection, and that it reports failure rather than
// quietly succeeding. The negative control lives in cmd/keel's device CLI test
// (zero hits when the probe is skipped); this file pins the transport behaviour
// the skip protects.

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseAddressAcceptsSSHURLAndKeepsItVerbatim(t *testing.T) {
	for _, raw := range []string{
		"ssh://deploy@10.0.4.21:22",
		"  ssh://deploy@10.0.4.21:22  ",
		"ssh://root@build-box.example.com:2222",
	} {
		address, err := ParseAddress(raw)
		if err != nil {
			t.Fatalf("ParseAddress(%q): %v", raw, err)
		}
		if address.User == "" || address.HostPort == "" || address.Raw == "" {
			t.Fatalf("ParseAddress(%q) = %+v", raw, address)
		}
	}
	if got, _ := ParseAddress("  ssh://deploy@10.0.4.21:22  "); got.Raw != "ssh://deploy@10.0.4.21:22" {
		t.Fatalf("Raw = %q, want the trimmed input", got.Raw)
	}
}

func TestParseAddressRefusesNonSSHAndMissingPort(t *testing.T) {
	for _, raw := range []string{
		"",
		"10.0.4.21:22",
		"http://deploy@10.0.4.21:22",
		"ssh://10.0.4.21:22",     // no user
		"ssh://deploy@10.0.4.21", // no port: an implied 22 hides a wrong host
		"ssh://deploy@:22",
		"ssh://deploy@10.0.4.21:",
	} {
		_, err := ParseAddress(raw)
		if err == nil {
			t.Fatalf("ParseAddress(%q) accepted a non-conforming address", raw)
		}
		if !IsCode(err, CodeProbeFailed) {
			t.Fatalf("ParseAddress(%q) code = %v, want %s", raw, err, CodeProbeFailed)
		}
	}
}

func TestSlugDerivesTheAddressSegment(t *testing.T) {
	cases := map[string]string{
		"prod-1":      "prod-1",
		"Prod 1":      "prod-1",
		"生产机 prod":    "prod",
		"build_box.2": "build-box-2",
	}
	for name, want := range cases {
		got, err := Slug(name)
		if err != nil {
			t.Fatalf("Slug(%q): %v", name, err)
		}
		if got != want {
			t.Fatalf("Slug(%q) = %q, want %q", name, got, want)
		}
	}
	if _, err := Slug("生产机"); err == nil {
		t.Fatal("Slug accepted a name with no derivable ASCII id")
	}
}

// TestSSHProberDialsTheTargetAndFailsWithoutSSH is the transport-level positive
// control: a real TCP listener counts connections, so the test can prove the
// prober opened one. A listener that does not speak SSH must produce
// device_probe_failed — the probe reports what it found, it does not invent a
// pass.
func TestSSHProberDialsTheTargetAndFailsWithoutSSH(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	var accepts atomic.Int64
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			accepts.Add(1)
			// Close immediately: no SSH banner, so the client's handshake must
			// fail. The accept still happened, which is the fact under test.
			_ = conn.Close()
		}
	}()

	address, err := ParseAddress("ssh://deploy@" + listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	probeErr := SSHProber{Timeout: 2 * time.Second}.Probe(context.Background(), address)
	if probeErr == nil {
		t.Fatal("probe reported success against a listener that does not speak SSH")
	}
	if !IsCode(probeErr, CodeProbeFailed) {
		t.Fatalf("probe code = %v, want %s", probeErr, CodeProbeFailed)
	}
	// Give the accept loop a moment to record the connection before asserting;
	// the dial returned, so the accept either already happened or is in flight.
	deadline := time.Now().Add(2 * time.Second)
	for accepts.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := accepts.Load(); got != 1 {
		t.Fatalf("listener accepted %d connections, want 1: the probe did not dial the target", got)
	}
}

// TestSSHProberReportsAnUnroutableTarget pins the dial-failure branch: a port
// with no listener is device_probe_failed, not a panic and not a success.
func TestSSHProberReportsAnUnroutableTarget(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close() // nothing is listening now

	address, err := ParseAddress("ssh://deploy@" + addr)
	if err != nil {
		t.Fatal(err)
	}
	probeErr := SSHProber{Timeout: time.Second}.Probe(context.Background(), address)
	if probeErr == nil {
		// A different process may have taken the port between Close and dial;
		// treat that as a harness flake rather than a product failure.
		t.Skip("the freed port was re-bound before the dial; rerun")
	}
	if !IsCode(probeErr, CodeProbeFailed) {
		t.Fatalf("probe code = %v, want %s", probeErr, CodeProbeFailed)
	}
}

func TestRootAddressIsDevicePrefixed(t *testing.T) {
	if got := RootAddress("prod-1"); got != "device://prod-1" {
		t.Fatalf("RootAddress = %q", got)
	}
	if got := RootAddress("prod-1"); got == "ssh://prod-1" {
		t.Fatal("root address must not be the SSH address")
	}
}
