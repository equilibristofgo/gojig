package sqltrace

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildPGFrame(msgType byte, payload []byte) []byte {
	var buf bytes.Buffer
	buf.WriteByte(msgType)
	_ = binary.Write(&buf, binary.BigEndian, uint32(4+len(payload)))
	buf.Write(payload)
	return buf.Bytes()
}

func buildStartupPacket(code int32, extra []byte) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.BigEndian, uint32(8+len(extra)))
	_ = binary.Write(&buf, binary.BigEndian, code)
	buf.Write(extra)
	return buf.Bytes()
}

func TestProxyCapturesSimpleExtendedAndErrors(t *testing.T) {
	// 1. Start a minimal fake Postgres v3 server
	pgLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake pg: %v", err)
	}
	defer func() { _ = pgLn.Close() }()

	go func() {
		conn, err := pgLn.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		r := bufio.NewReader(conn)

		// Expect SSLRequest -> respond 'N'
		sslHdr := make([]byte, 8)
		if _, err := io.ReadFull(r, sslHdr); err != nil {
			return
		}
		_, _ = conn.Write([]byte{'N'})

		// Expect StartupMessage
		stHdr := make([]byte, 8)
		if _, err := io.ReadFull(r, stHdr); err != nil {
			return
		}
		stLen := int(binary.BigEndian.Uint32(stHdr[0:4]))
		if stLen > 8 {
			_, _ = io.ReadFull(r, make([]byte, stLen-8))
		}
		// Send ReadyForQuery ('Z')
		_, _ = conn.Write(buildPGFrame('Z', []byte{'I'}))

		// Handle frames until EOF
		for {
			msgType, payload, _, err := readPGMessage(r)
			if err != nil {
				return
			}
			switch msgType {
			case 'Q':
				sqlStr, _ := readCString(payload)
				if strings.Contains(sqlStr, "DUPLICATE") {
					var errPayload bytes.Buffer
					errPayload.WriteByte('C')
					errPayload.WriteString("23505\x00")
					errPayload.WriteByte('M')
					errPayload.WriteString("duplicate key value violates unique constraint\x00")
					errPayload.WriteByte('n')
					errPayload.WriteString("devices_pkey\x00")
					errPayload.WriteByte('t')
					errPayload.WriteString("devices\x00")
					errPayload.WriteByte(0)
					_, _ = conn.Write(buildPGFrame('E', errPayload.Bytes()))
				} else {
					_, _ = conn.Write(buildPGFrame('C', []byte("SELECT 3\x00")))
				}
			case 'E':
				_, _ = conn.Write(buildPGFrame('C', []byte("INSERT 0 1\x00")))
			}
		}
	}()

	// 2. Start SQLTrace Proxy pointing to fake Postgres
	tracePath := filepath.Join(t.TempDir(), "trace.jsonl")
	proxy, err := StartProxy("127.0.0.1:0", pgLn.Addr().String(), tracePath)
	if err != nil {
		t.Fatalf("StartProxy: %v", err)
	}
	defer func() { _ = proxy.Close() }()

	// 3. Connect as a Postgres v3 client
	c, err := net.DialTimeout("tcp", proxy.Addr(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	cr := bufio.NewReader(c)

	// SSLRequest -> expect 'N'
	_, _ = c.Write(buildStartupPacket(pgSSLRequestCode, nil))
	var sslAck [1]byte
	if _, err := io.ReadFull(cr, sslAck[:]); err != nil || sslAck[0] != 'N' {
		t.Fatalf("expected SSL 'N', got %q (err=%v)", sslAck[0], err)
	}

	// StartupMessage v3.0 -> expect 'Z'
	_, _ = c.Write(buildStartupPacket(196608, []byte("user\x00postgres\x00\x00")))
	mt, _, _, err := readPGMessage(cr)
	if err != nil || mt != 'Z' {
		t.Fatalf("expected ReadyForQuery 'Z', got %q (err=%v)", mt, err)
	}

	// Query 1: Simple Query SELECT
	_, _ = c.Write(buildPGFrame('Q', []byte("SELECT id FROM devices WHERE id = 42\x00")))
	mt, _, _, err = readPGMessage(cr)
	if err != nil || mt != 'C' {
		t.Fatalf("expected CommandComplete 'C', got %q (err=%v)", mt, err)
	}

	// Query 2: Extended Query (Parse + Bind with 2 params + Execute)
	var parseP bytes.Buffer
	parseP.WriteString("stmt1\x00INSERT INTO devices(id, name) VALUES($1, $2)\x00")
	_ = binary.Write(&parseP, binary.BigEndian, uint16(0))
	_, _ = c.Write(buildPGFrame('P', parseP.Bytes()))

	var bindP bytes.Buffer
	bindP.WriteString("portal1\x00stmt1\x00")
	_ = binary.Write(&bindP, binary.BigEndian, uint16(0)) // 0 format codes
	_ = binary.Write(&bindP, binary.BigEndian, uint16(2)) // 2 params
	_ = binary.Write(&bindP, binary.BigEndian, int32(5))
	bindP.WriteString("dev_1")
	_ = binary.Write(&bindP, binary.BigEndian, int32(-1)) // NULL
	_, _ = c.Write(buildPGFrame('B', bindP.Bytes()))

	var execP bytes.Buffer
	execP.WriteString("portal1\x00")
	_ = binary.Write(&execP, binary.BigEndian, int32(0))
	_, _ = c.Write(buildPGFrame('E', execP.Bytes()))

	mt, _, _, err = readPGMessage(cr)
	if err != nil || mt != 'C' {
		t.Fatalf("expected CommandComplete 'C' for extended query, got %q (err=%v)", mt, err)
	}

	// Query 3: Simple Query triggering ErrorResponse (SQLSTATE 23505)
	_, _ = c.Write(buildPGFrame('Q', []byte("INSERT INTO devices VALUES ('DUPLICATE')\x00")))
	mt, _, _, err = readPGMessage(cr)
	if err != nil || mt != 'E' {
		t.Fatalf("expected ErrorResponse 'E', got %q (err=%v)", mt, err)
	}

	_ = c.Close()
	_ = proxy.Close()

	events := proxy.Events()
	if len(events) != 3 {
		t.Fatalf("expected 3 captured events, got %d: %+v", len(events), events)
	}

	if events[0].Protocol != "simple" || events[0].Rows != 3 || !strings.Contains(events[0].SQL, "SELECT id") {
		t.Errorf("unexpected event[0]: %+v", events[0])
	}
	if events[1].Protocol != "extended" || events[1].Rows != 1 || len(events[1].Params) != 2 || events[1].Params[0] != "dev_1" || events[1].Params[1] != "NULL" {
		t.Errorf("unexpected event[1]: %+v", events[1])
	}
	if events[2].SQLState != "23505" || events[2].Constraint != "devices_pkey" || events[2].Table != "devices" {
		t.Errorf("unexpected event[2]: %+v", events[2])
	}

	// Verify JSONL file written
	rawFile, err := os.ReadFile(tracePath)
	if err != nil || len(strings.Split(strings.TrimSpace(string(rawFile)), "\n")) != 3 {
		t.Fatalf("expected 3 JSONL lines in %s, err=%v", tracePath, err)
	}
}

func TestAnalyzeEventsDetectsNPlusOneAndUncommittedTx(t *testing.T) {
	events := []QueryEvent{
		{SQL: "BEGIN", DurationMs: 0.5},
		{SQL: "SELECT * FROM devices WHERE id = 'd1'", DurationMs: 2.0},
		{SQL: "SELECT * FROM devices WHERE id = 'd2'", DurationMs: 2.0},
		{SQL: "SELECT * FROM devices WHERE id = 'd3'", DurationMs: 2.0},
		{SQL: "SELECT * FROM devices WHERE id = 'd4'", DurationMs: 2.0},
		{SQL: "SELECT * FROM devices WHERE id = 'd5'", DurationMs: 120.0, Rows: 1},
		{SQL: "INSERT INTO orders VALUES (1)", SQLState: "23503", ErrorMsg: "fk violation", Constraint: "orders_user_fk"},
	}

	a := AnalyzeEvents(events, 100.0, 5)
	if a.TotalQueries != 7 || a.TotalErrors != 1 || a.UncommittedTx != 1 {
		t.Fatalf("unexpected analysis counts: %+v", a)
	}
	if len(a.NPlusOneAlerts) != 1 || a.NPlusOneAlerts[0].Count != 5 {
		t.Fatalf("expected 1 N+1 alert with count 5, got %+v", a.NPlusOneAlerts)
	}
	if len(a.SlowQueries) != 1 {
		t.Fatalf("expected 1 slow query, got %+v", a.SlowQueries)
	}
	compact := a.FormatCompact()
	if !strings.Contains(compact, "23503") || !strings.Contains(compact, "N+1 QUERY PATTERNS") || !strings.Contains(compact, "1 uncommitted") {
		t.Fatalf("unexpected FormatCompact:\n%s", compact)
	}
}

func TestRewriteDatabaseURL(t *testing.T) {
	rewritten, upstream, err := RewriteDatabaseURL("postgres://user:pass@db.local:5433/vericool?sslmode=require", "127.0.0.1:15432")
	if err != nil {
		t.Fatalf("RewriteDatabaseURL: %v", err)
	}
	if upstream != "db.local:5433" {
		t.Fatalf("expected upstream db.local:5433, got %q", upstream)
	}
	if !strings.Contains(rewritten, "127.0.0.1:15432") || !strings.Contains(rewritten, "sslmode=disable") {
		t.Fatalf("unexpected rewritten URL: %q", rewritten)
	}
}
