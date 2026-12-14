package lsp

import (
	"bufio"
	"encoding/json"
	"io"
	"testing"
)

func TestListenLoopRoutesResponseToPendingChannel(t *testing.T) {
	pr, pw := io.Pipe()
	c := &GoplsMCPClient{
		reader:  bufio.NewReader(pr),
		pending: make(map[int64]chan RPCResponse),
	}

	ch := make(chan RPCResponse, 1)
	c.pending[42] = ch

	done := make(chan struct{})
	go func() {
		c.listenLoop()
		close(done)
	}()

	payload := RPCResponse{
		JSONRPC: "2.0",
		ID:      42,
		Result:  json.RawMessage(`{"ok":true}`),
	}
	line, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	if _, err := pw.Write(append(line, '\n')); err != nil {
		t.Fatalf("pipe write failed: %v", err)
	}
	_ = pw.Close()

	got := <-ch
	if got.ID != 42 || string(got.Result) != `{"ok":true}` {
		t.Fatalf("unexpected response: %+v", got)
	}
	<-done
}
