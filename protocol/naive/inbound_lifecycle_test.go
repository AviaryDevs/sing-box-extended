package naive

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/auth"

	"golang.org/x/net/http2"
)

func TestNaiveHTTPListenerRestartsOnSamePort(t *testing.T) {
	transport := &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, address string, _ *tls.Config) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
	var port uint16
	for range 2 {
		owner, scope := startNaiveTestInbound(t, port)
		address := owner.listener.TCPListener().Addr().(*net.TCPAddr)
		port = uint16(address.Port)
		// A local non-CONNECT request proves Serve has taken the listener.
		// It is rejected before authentication or routing is used.
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+address.String(), nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := resp.Body.Close(); err != nil {
			t.Fatal(err)
		}
		if resp.ProtoMajor != 2 || resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("unexpected response: %s %s", resp.Proto, resp.Status)
		}
		transport.CloseIdleConnections()
		if err := scope.Close(); err != nil {
			t.Fatalf("closing the HTTP inbound: %v", err)
		}
	}
}

func TestNaiveHTTPListenerKeepsUDPCloseError(t *testing.T) {
	owner, scope := startNaiveTestInbound(t, 0)
	udp, err := owner.listener.ListenUDP()
	if err != nil {
		t.Fatal(err)
	}
	if err := udp.Close(); err != nil {
		t.Fatal(err)
	}
	err = scope.Close()
	var op *net.OpError
	if !errors.As(err, &op) || op.Op != "close" || op.Source != udp.LocalAddr() || !errors.Is(op.Err, net.ErrClosed) {
		t.Fatalf("UDP close error lost: %v", err)
	}
}

func startNaiveTestInbound(t *testing.T, port uint16) (*Inbound, *adapter.Scope) {
	t.Helper()
	logger := log.NewNOPFactory().Logger()
	scope := adapter.NewScope(t.Context(), logger)
	t.Cleanup(func() {
		if err := scope.Close(); err != nil {
			t.Error(err)
		}
	})
	owner, err := NewInbound(t.Context(), nil, logger, "naive", option.NaiveInboundOptions{
		ListenOptions: option.ListenOptions{ListenPort: port},
		Users:         []auth.User{{Username: "test", Password: "test"}},
		Network:       "tcp",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := scope.Start("naive", owner, adapter.StartStateStart); err != nil {
		t.Fatal(err)
	}
	return owner.(*Inbound), scope
}
