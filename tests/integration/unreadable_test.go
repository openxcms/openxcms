package integration

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openxcms/internal/objstore"
)

// A query can be sent and still fail: its answer is cut off, or holds a value
// the program cannot read. The faults tracer counts the first value read from
// each answer as a step of its own, which a plan can make fail. To do so it
// lends the connection a type map whose codecs ask the plan first, and takes
// it back when the query ends.

var errUnreadable = errors.New("the test made this answer unreadable")

type lent struct {
	own    pgtype.Map // the connection's own map, while the other is lent
	broken pgtype.Map
	p      *plan
	sql    string
	begun  bool // a value of this answer has been asked for
	fails  bool
}

var lentTo sync.Map // *pgx.Conn → *lent

func (l *lent) read() error {
	if l.p == nil {
		return nil
	}
	if !l.begun {
		if sending() {
			return nil
		}
		l.begun = true
		l.fails = l.p.step("read "+l.sql, l.sql)
	}
	if l.fails {
		return errUnreadable
	}
	return nil
}

// sending says whether the driver is still preparing the query's parameters:
// it reads a few of them back, to put them in another format.
func sending() bool {
	pc := make([]uintptr, 24)
	frames := runtime.CallersFrames(pc[:runtime.Callers(3, pc)])
	for {
		f, more := frames.Next()
		if strings.Contains(f.Function, "encodePlanDriverValuer") {
			return true
		}
		if !more {
			return false
		}
	}
}

// step counts one thing that can fail, and says whether it is to fail now.
func (p *plan) step(shape, sql string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seen++
	_, _ = io.WriteString(p.shape, shape+"\x00")
	if p.seen == p.fail {
		p.hit = sql
	}
	return p.seen == p.fail
}

func lend(c *pgx.Conn, p *plan, sql string) {
	v, ok := lentTo.Load(c)
	if !ok {
		l := &lent{}
		m := pgtype.NewMap()
		for oid := uint32(1); oid < 10000; oid++ {
			if t, ok := c.TypeMap().TypeForOID(oid); ok {
				m.RegisterType(&pgtype.Type{Name: t.Name, OID: t.OID, Codec: asking{t.Codec, l}})
			}
		}
		// The driver reads text into a string or bytes, whatever the column's
		// type, without a codec. Its memory of plans is the only way in.
		f := reflect.ValueOf(m).Elem().FieldByName("memoizedScanPlans")
		memo := *(*map[uint32]map[reflect.Type][2]pgtype.ScanPlan)(unsafe.Pointer(f.UnsafeAddr()))
		plain := pgtype.NewMap()
		for oid := uint32(1); oid < 10000; oid++ {
			if _, ok := m.TypeForOID(oid); !ok {
				continue
			}
			memo[oid] = map[reflect.Type][2]pgtype.ScanPlan{}
			for _, target := range []any{new(string), new([]byte)} {
				var plans [2]pgtype.ScanPlan
				plans[pgtype.TextFormatCode] = askingPlan{plain.PlanScan(oid, pgtype.TextFormatCode, target), l}
				if oid == pgtype.TextOID || oid == pgtype.VarcharOID {
					plans[pgtype.BinaryFormatCode] = askingPlan{plain.PlanScan(oid, pgtype.BinaryFormatCode, target), l}
				}
				memo[oid][reflect.TypeOf(target)] = plans
			}
		}
		l.broken = *m
		v, _ = lentTo.LoadOrStore(c, l)
	}
	l := v.(*lent)
	if l.p == nil {
		l.own = *c.TypeMap()
		*c.TypeMap() = l.broken
	}
	l.p, l.sql, l.begun, l.fails = p, sql, false, false
}

func takeBack(c *pgx.Conn) {
	if v, ok := lentTo.Load(c); ok {
		if l := v.(*lent); l.p != nil {
			*c.TypeMap() = l.own
			l.p = nil
		}
	}
}

type asking struct {
	pgtype.Codec
	l *lent
}

func (a asking) PlanScan(m *pgtype.Map, oid uint32, format int16, target any) pgtype.ScanPlan {
	if p := a.Codec.PlanScan(m, oid, format, target); p != nil {
		return askingPlan{p, a.l}
	}
	return nil
}

func (a asking) DecodeDatabaseSQLValue(m *pgtype.Map, oid uint32, format int16, src []byte) (driver.Value, error) {
	if err := a.l.read(); err != nil {
		return nil, err
	}
	return a.Codec.DecodeDatabaseSQLValue(m, oid, format, src)
}

func (a asking) DecodeValue(m *pgtype.Map, oid uint32, format int16, src []byte) (any, error) {
	if err := a.l.read(); err != nil {
		return nil, err
	}
	return a.Codec.DecodeValue(m, oid, format, src)
}

type askingPlan struct {
	pgtype.ScanPlan
	l *lent
}

func (a askingPlan) Scan(src []byte, target any) error {
	if err := a.l.read(); err != nil {
		return err
	}
	return a.ScanPlan.Scan(src, target)
}

// shaky is an object store whose reads and writes are steps of a plan, so the
// sweeps lose a document's bytes as they lose a query. Releasing a staged
// upload is housekeeping after the commit, and is left alone.
type shaky struct{ objstore.Dir }

var errStore = errors.New("the test made the object store fail")

func (s shaky) fails(ctx context.Context, what string) bool {
	p, _ := ctx.Value(faultKey{}).(*plan)
	return p != nil && p.step("store "+what, "the object store: "+what)
}

func (s shaky) Put(ctx context.Context, data []byte) (objstore.Ref, error) {
	if s.fails(ctx, "put") {
		return "", errStore
	}
	return s.Dir.Put(ctx, data)
}

func (s shaky) Get(ctx context.Context, ref objstore.Ref) ([]byte, error) {
	if s.fails(ctx, "get") {
		return nil, errStore
	}
	return s.Dir.Get(ctx, ref)
}

func (s shaky) Stage(ctx context.Context, owner, name, mediaType string, data []byte) (objstore.Upload, error) {
	if s.fails(ctx, "stage") {
		return objstore.Upload{}, errStore
	}
	return s.Dir.Stage(ctx, owner, name, mediaType, data)
}

func (s shaky) Lookup(ctx context.Context, owner, id string) (objstore.Upload, error) {
	if s.fails(ctx, "lookup") {
		return objstore.Upload{}, errStore
	}
	return s.Dir.Lookup(ctx, owner, id)
}

func (s shaky) Claim(ctx context.Context, owner, id, sha string) (objstore.Upload, objstore.Ref, error) {
	if s.fails(ctx, "claim") {
		return objstore.Upload{}, "", errStore
	}
	return s.Dir.Claim(ctx, owner, id, sha)
}
