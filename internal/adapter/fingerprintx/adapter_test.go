package fingerprintx_test

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/fingerprintx"
	"github.com/xyuxu/xlens/internal/capability"
)

// fakeSSHServer accepts connections and answers the SSH identification
// banner plus a syntactically valid kexinit whose algorithm lists are
// deliberately incompatible ("zzz"): the real fingerprintx engine parses the
// handshake, fails algorithm agreement and falls back to the banner-only
// service payload — exactly the identification path we assert on.
func fakeSSHServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				_, _ = c.Write([]byte("SSH-2.0-OpenSSH_8.4p1 Debian-5+deb10u1\r\n"))
				r := bufio.NewReader(c)
				// client identification string
				if _, err := r.ReadString('\n'); err != nil {
					return
				}
				// client kexinit: consume the framed packet without parsing
				_ = c.SetReadDeadline(time.Now().Add(time.Second))
				buf := make([]byte, 4096)
				_, _ = r.Read(buf)
				// server kexinit: SSH_MSG_KEXINIT with junk-only name lists
				_, _ = c.Write(kexinitJunk())
			}(conn)
		}
	}()
	return ln.Addr().String()
}

// kexinitJunk builds one SSH binary packet carrying a KEXINIT whose ten
// algorithm name-lists each contain only "zzz" — valid framing, no overlap
// with any real client proposal.
func kexinitJunk() []byte {
	payload := []byte{20}                          // SSH_MSG_KEXINIT
	payload = append(payload, make([]byte, 16)...) // cookie
	for i := 0; i < 10; i++ {                      // kex..languages_s2c
		list := []byte("zzz")
		payload = append(payload, byte(len(list)>>24), byte(len(list)>>16), byte(len(list)>>8), byte(len(list)))
		payload = append(payload, list...)
	}
	payload = append(payload, 0, 0, 0, 0, 0) // first_kex_follows=false, reserved
	// framing: [len][padlen][payload][padding], pad >= 4
	pad := 8
	length := 1 + len(payload) + pad
	pkt := make([]byte, 4, 4+length)
	pkt[0], pkt[1], pkt[2], pkt[3] = byte(length>>24), byte(length>>16), byte(length>>8), byte(length)
	pkt = append(pkt, byte(pad))
	pkt = append(pkt, payload...)
	pkt = append(pkt, make([]byte, pad)...)
	return pkt
}

func TestFingerprintSSH(t *testing.T) {
	if testing.Short() {
		t.Skip("network listener test")
	}
	addr := fakeSSHServer(t)
	ad := fingerprintx.New(fingerprintx.Config{Timeout: 3 * time.Second, Concurrency: 2}, nil)
	var got []capability.FingerprintResult
	err := ad.Fingerprint(context.Background(), capability.FingerprintQuery{
		Targets: []string{addr, "127.0.0.1:1"}, // :1 refused → skipped, not an error
	}, func(r capability.FingerprintResult) error {
		got = append(got, r)
		return nil
	})
	require.NoError(t, err)
	require.Len(t, got, 1)
	r := got[0]
	require.Equal(t, "ssh", r.Protocol)
	require.Equal(t, "tcp", r.Transport)
	require.False(t, r.TLS)
	require.Contains(t, r.Banner, "OpenSSH")
	host, portStr, _ := net.SplitHostPort(addr)
	require.Equal(t, host, r.IP)
	require.Equal(t, portStr, fmt.Sprint(r.Port))
}

func TestFingerprintBadTargetsSkipped(t *testing.T) {
	ad := fingerprintx.New(fingerprintx.Config{Timeout: time.Second, Concurrency: 2}, nil)
	var got []capability.FingerprintResult
	err := ad.Fingerprint(context.Background(), capability.FingerprintQuery{
		Targets: []string{"not-a-target", "127.0.0.1", "127.0.0.1:0"},
	}, func(r capability.FingerprintResult) error {
		got = append(got, r)
		return nil
	})
	require.NoError(t, err, "malformed targets are skipped, not fatal")
	require.Empty(t, got)
}

func TestFingerprintContextCancel(t *testing.T) {
	addr := fakeSSHServer(t)
	ad := fingerprintx.New(fingerprintx.Config{Timeout: time.Second, Concurrency: 1}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := ad.Fingerprint(ctx, capability.FingerprintQuery{Targets: []string{addr}},
		func(capability.FingerprintResult) error { return nil })
	require.Error(t, err)
	require.True(t, strings.Contains(fmt.Sprint(err), "context"))
}
