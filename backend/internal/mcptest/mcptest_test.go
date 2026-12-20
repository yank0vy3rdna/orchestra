package mcptest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yank0vy3rdna/orchestra/internal/store"
)

func fakeServer(t *testing.T, sse bool, failInit bool) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ok" {
			http.Error(w, "unauthorized", 401)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		_ = json.Unmarshal(b, &req)
		var body string
		switch req.Method {
		case "initialize":
			if failInit {
				body = fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"message":"bad things"}}`, req.ID)
			} else {
				body = fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"serverInfo":{"name":"fake","version":"1.2"}}}`, req.ID)
			}
		case "tools/list":
			body = fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"a"},{"name":"b"}]}}`, req.ID)
		default:
			w.WriteHeader(202)
			return
		}
		if sse {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", body)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, body)
	}))
}

func TestStreamableHTTP(t *testing.T) {
	for _, sse := range []bool{false, true} {
		srv := fakeServer(t, sse, false)
		res := RunHTTP(context.Background(), &store.MCPServer{Transport: "http", URL: srv.URL, Headers: map[string]string{"Authorization": "Bearer ok"}})
		srv.Close()
		if !res.OK || res.ServerName != "fake" || res.ToolCount != 2 {
			t.Errorf("sse=%v: %+v", sse, res)
		}
	}
}

func TestHTTPErrors(t *testing.T) {
	srv := fakeServer(t, false, false)
	defer srv.Close()
	if res := RunHTTP(context.Background(), &store.MCPServer{Transport: "http", URL: srv.URL}); res.OK || res.Error == "" {
		t.Errorf("expected auth failure: %+v", res)
	}
	bad := fakeServer(t, false, true)
	defer bad.Close()
	res := RunHTTP(context.Background(), &store.MCPServer{Transport: "http", URL: bad.URL, Headers: map[string]string{"Authorization": "Bearer ok"}})
	if res.OK || res.Error != "bad things" {
		t.Errorf("expected rpc error: %+v", res)
	}
}
