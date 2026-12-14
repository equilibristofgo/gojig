package sqltrace

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	pgSSLRequestCode int32 = 80877103 // 0x04d2162f
)

// QueryEvent captures a single executed SQL query observed on the Postgres v3 wire protocol.
type QueryEvent struct {
	Timestamp  time.Time `json:"ts"`
	ConnID     int       `json:"conn_id"`
	Protocol   string    `json:"protocol"` // "simple" or "extended"
	SQL        string    `json:"sql"`
	Params     []string  `json:"params,omitempty"`
	DurationMs float64   `json:"duration_ms"`
	CommandTag string    `json:"command_tag,omitempty"`
	Rows       int       `json:"rows,omitempty"`
	SQLState   string    `json:"sqlstate,omitempty"`
	ErrorMsg   string    `json:"error,omitempty"`
	Detail     string    `json:"detail,omitempty"`
	Constraint string    `json:"constraint,omitempty"`
	Table      string    `json:"table,omitempty"`
}

// Proxy is a transparent, zero-dependency PostgreSQL v3 wire-protocol proxy that
// forwards traffic verbatim while recording queries, bound parameters, latencies,
// row counts, and SQLSTATE errors for E2E / integration test debugging.
type Proxy struct {
	upstream string
	ln       net.Listener
	outFile  *os.File

	mu        sync.Mutex
	events    []QueryEvent
	nextConn  int
	closed    bool
	tlsBypass int
	wg        sync.WaitGroup
}

// StartProxy starts a Postgres v3 wire proxy listening on listenAddr (e.g. "127.0.0.1:0")
// forwarding to upstreamAddr (e.g. "127.0.0.1:5432"). If outPath is non-empty, each
// QueryEvent is appended as JSONL.
func StartProxy(listenAddr, upstreamAddr, outPath string) (*Proxy, error) {
	if strings.TrimSpace(listenAddr) == "" {
		listenAddr = "127.0.0.1:0"
	}
	if strings.TrimSpace(upstreamAddr) == "" {
		upstreamAddr = "127.0.0.1:5432"
	}
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return nil, fmt.Errorf("sqltrace listen %s: %w", listenAddr, err)
	}
	var outFile *os.File
	if strings.TrimSpace(outPath) != "" {
		outFile, err = os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			_ = ln.Close()
			return nil, fmt.Errorf("sqltrace open out %s: %w", outPath, err)
		}
	}
	p := &Proxy{
		upstream: upstreamAddr,
		ln:       ln,
		outFile:  outFile,
	}
	p.wg.Add(1)
	go p.acceptLoop()
	return p, nil
}

// Addr returns the actual host:port the proxy is listening on.
func (p *Proxy) Addr() string {
	return p.ln.Addr().String()
}

// Close stops accepting new connections, waits briefly for active connections, and closes files.
func (p *Proxy) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.mu.Unlock()

	err := p.ln.Close()
	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
	if p.outFile != nil {
		_ = p.outFile.Close()
	}
	return err
}

// Events returns a snapshot copy of all captured QueryEvents.
func (p *Proxy) Events() []QueryEvent {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]QueryEvent, len(p.events))
	copy(out, p.events)
	return out
}

func (p *Proxy) recordEvent(ev QueryEvent) {
	p.mu.Lock()
	p.events = append(p.events, ev)
	if p.outFile != nil {
		if b, err := json.Marshal(ev); err == nil {
			_, _ = p.outFile.Write(append(b, '\n'))
		}
	}
	p.mu.Unlock()
}

func (p *Proxy) acceptLoop() {
	defer p.wg.Done()
	for {
		clientConn, err := p.ln.Accept()
		if err != nil {
			return
		}
		p.mu.Lock()
		p.nextConn++
		connID := p.nextConn
		p.mu.Unlock()

		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			p.handleConn(connID, clientConn)
		}()
	}
}

type pendingQuery struct {
	protocol string
	sql      string
	params   []string
	started  time.Time
}

type connState struct {
	mu      sync.Mutex
	stmts   map[string]string
	portals map[string]struct {
		sql    string
		params []string
	}
	queue []pendingQuery
}

func (p *Proxy) handleConn(connID int, client net.Conn) {
	defer func() { _ = client.Close() }()

	upstream, err := net.DialTimeout("tcp", p.upstream, 5*time.Second)
	if err != nil {
		return
	}
	defer func() { _ = upstream.Close() }()

	cReader := bufio.NewReader(client)
	uReader := bufio.NewReader(upstream)

	// 1. Handle Postgres startup handshake (optional SSLRequest followed by StartupMessage)
	for {
		hdr := make([]byte, 8)
		if _, err := io.ReadFull(cReader, hdr); err != nil {
			return
		}
		msgLen := int(binary.BigEndian.Uint32(hdr[0:4]))
		code := int32(binary.BigEndian.Uint32(hdr[4:8]))
		if msgLen < 8 || msgLen > 1<<20 {
			return
		}
		rest := make([]byte, msgLen-8)
		if len(rest) > 0 {
			if _, err := io.ReadFull(cReader, rest); err != nil {
				return
			}
		}
		if _, err := upstream.Write(hdr); err != nil {
			return
		}
		if len(rest) > 0 {
			if _, err := upstream.Write(rest); err != nil {
				return
			}
		}

		if code == pgSSLRequestCode {
			// Upstream replies with single byte: 'S' (TLS) or 'N' (cleartext)
			var sslResp [1]byte
			if _, err := io.ReadFull(uReader, sslResp[:]); err != nil {
				return
			}
			if _, err := client.Write(sslResp[:]); err != nil {
				return
			}
			if sslResp[0] == 'S' {
				// Transparent TLS pass-through (cannot inspect encrypted frames)
				p.mu.Lock()
				p.tlsBypass++
				p.mu.Unlock()
				p.pipeRaw(client, cReader, upstream, uReader)
				return
			}
			continue // Next packet is the cleartext StartupMessage
		}
		break
	}

	// 2. Cleartext Postgres v3 message inspection in both directions
	st := &connState{
		stmts: make(map[string]string),
		portals: make(map[string]struct {
			sql    string
			params []string
		}),
	}

	var dirWG sync.WaitGroup
	dirWG.Add(2)

	// Client -> Upstream
	go func() {
		defer dirWG.Done()
		defer func() {
			if tc, ok := upstream.(*net.TCPConn); ok {
				_ = tc.CloseWrite()
			}
		}()
		for {
			msgType, payload, raw, err := readPGMessage(cReader)
			if err != nil {
				return
			}
			p.inspectClientMsg(st, msgType, payload)
			if _, err := upstream.Write(raw); err != nil {
				return
			}
		}
	}()

	// Upstream -> Client
	go func() {
		defer dirWG.Done()
		defer func() {
			if tc, ok := client.(*net.TCPConn); ok {
				_ = tc.CloseWrite()
			}
		}()
		for {
			msgType, payload, raw, err := readPGMessage(uReader)
			if err != nil {
				return
			}
			p.inspectServerMsg(connID, st, msgType, payload)
			if _, err := client.Write(raw); err != nil {
				return
			}
		}
	}()

	dirWG.Wait()
}

func (p *Proxy) pipeRaw(client net.Conn, cReader *bufio.Reader, upstream net.Conn, uReader *bufio.Reader) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(upstream, cReader)
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(client, uReader)
	}()
	wg.Wait()
}

func readPGMessage(r *bufio.Reader) (byte, []byte, []byte, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, nil, err
	}
	msgType := hdr[0]
	msgLen := int(binary.BigEndian.Uint32(hdr[1:5]))
	if msgLen < 4 || msgLen > 64<<20 {
		return 0, nil, nil, fmt.Errorf("invalid postgres frame length %d", msgLen)
	}
	raw := make([]byte, 1+msgLen)
	copy(raw[:5], hdr[:])
	if msgLen > 4 {
		if _, err := io.ReadFull(r, raw[5:]); err != nil {
			return 0, nil, nil, err
		}
	}
	return msgType, raw[5:], raw, nil
}

func readCString(b []byte) (string, []byte) {
	idx := 0
	for idx < len(b) && b[idx] != 0 {
		idx++
	}
	if idx >= len(b) {
		return string(b), nil
	}
	return string(b[:idx]), b[idx+1:]
}

func (p *Proxy) inspectClientMsg(st *connState, msgType byte, payload []byte) {
	st.mu.Lock()
	defer st.mu.Unlock()

	switch msgType {
	case 'Q': // Simple Query
		sqlStr, _ := readCString(payload)
		sqlStr = strings.TrimSpace(sqlStr)
		if sqlStr != "" {
			st.queue = append(st.queue, pendingQuery{
				protocol: "simple",
				sql:      sqlStr,
				started:  time.Now(),
			})
		}
	case 'P': // Parse: stmtName\0 query\0 ...
		stmtName, rest := readCString(payload)
		sqlStr, _ := readCString(rest)
		st.stmts[stmtName] = strings.TrimSpace(sqlStr)
	case 'B': // Bind: portalName\0 stmtName\0 int16(fmtCount) [int16...] int16(paramCount) [int32 len + val]...
		portalName, rest := readCString(payload)
		stmtName, rest := readCString(rest)
		params := parseBindParams(rest)
		st.portals[portalName] = struct {
			sql    string
			params []string
		}{
			sql:    st.stmts[stmtName],
			params: params,
		}
	case 'E': // Execute: portalName\0 int32(maxRows)
		portalName, _ := readCString(payload)
		if portal, ok := st.portals[portalName]; ok && portal.sql != "" {
			st.queue = append(st.queue, pendingQuery{
				protocol: "extended",
				sql:      portal.sql,
				params:   portal.params,
				started:  time.Now(),
			})
		}
	case 'C': // Close
		if len(payload) > 1 {
			name, _ := readCString(payload[1:])
			if payload[0] == 'S' {
				delete(st.stmts, name)
			} else if payload[0] == 'P' {
				delete(st.portals, name)
			}
		}
	}
}

func parseBindParams(b []byte) []string {
	if len(b) < 2 {
		return nil
	}
	fmtCount := int(binary.BigEndian.Uint16(b[0:2]))
	off := 2 + fmtCount*2
	if off+2 > len(b) {
		return nil
	}
	paramCount := int(binary.BigEndian.Uint16(b[off : off+2]))
	off += 2
	if paramCount == 0 {
		return nil
	}
	params := make([]string, 0, paramCount)
	for i := 0; i < paramCount && off+4 <= len(b); i++ {
		plen := int(int32(binary.BigEndian.Uint32(b[off : off+4])))
		off += 4
		if plen < 0 {
			params = append(params, "NULL")
			continue
		}
		if off+plen > len(b) {
			break
		}
		val := string(b[off : off+plen])
		if len(val) > 120 {
			val = val[:120] + "..."
		}
		params = append(params, val)
		off += plen
	}
	return params
}

func (p *Proxy) inspectServerMsg(connID int, st *connState, msgType byte, payload []byte) {
	switch msgType {
	case 'C': // CommandComplete
		tag, _ := readCString(payload)
		st.mu.Lock()
		if len(st.queue) == 0 {
			st.mu.Unlock()
			return
		}
		pq := st.queue[0]
		st.queue = st.queue[1:]
		st.mu.Unlock()

		p.recordEvent(QueryEvent{
			Timestamp:  pq.started,
			ConnID:     connID,
			Protocol:   pq.protocol,
			SQL:        pq.sql,
			Params:     pq.params,
			DurationMs: float64(time.Since(pq.started).Microseconds()) / 1000.0,
			CommandTag: tag,
			Rows:       parseCommandTagRows(tag),
		})
	case 'E': // ErrorResponse
		fields := parsePGErrorFields(payload)
		st.mu.Lock()
		var pq pendingQuery
		if len(st.queue) > 0 {
			pq = st.queue[0]
			st.queue = st.queue[1:]
		} else {
			pq = pendingQuery{protocol: "unknown", started: time.Now()}
		}
		st.mu.Unlock()

		p.recordEvent(QueryEvent{
			Timestamp:  pq.started,
			ConnID:     connID,
			Protocol:   pq.protocol,
			SQL:        pq.sql,
			Params:     pq.params,
			DurationMs: float64(time.Since(pq.started).Microseconds()) / 1000.0,
			SQLState:   fields['C'],
			ErrorMsg:   fields['M'],
			Detail:     fields['D'],
			Constraint: fields['n'],
			Table:      fields['t'],
		})
	}
}

func parseCommandTagRows(tag string) int {
	fields := strings.Fields(tag)
	if len(fields) == 0 {
		return 0
	}
	if n, err := strconv.Atoi(fields[len(fields)-1]); err == nil {
		return n
	}
	return 0
}

func parsePGErrorFields(b []byte) map[byte]string {
	out := make(map[byte]string)
	for len(b) > 0 && b[0] != 0 {
		ftype := b[0]
		val, rest := readCString(b[1:])
		out[ftype] = val
		b = rest
	}
	return out
}

// ServeUntilContext blocks until ctx is cancelled, then closes the proxy cleanly.
func (p *Proxy) ServeUntilContext(ctx context.Context) error {
	<-ctx.Done()
	err := p.Close()
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}
