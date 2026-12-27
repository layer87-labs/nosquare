package houses

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"math"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
)

// derived is a result that several tests of a package look at.
type derived struct {
	files  [sha256.Size]byte
	once   sync.Once
	b      *building.Building
	r      *geometry.Result
	err    error
	before uint64      // of b and r, as they were derived
	ready  atomic.Bool // all of the above is there
	users  sync.Map    // tests that look at it now
}

var shared struct {
	sync.Mutex
	last []*derived // the latest first
}

const kept = 8 // each takes some MB, and with the race detector many times that

// Derive loads and derives the files as they are now. The same files are derived once, because that is what the tests
// spend their time on. A test may set the fields of the Building, the Result, the Geometry and the Report it gets, but
// everything below belongs to all tests, and a test that changes it fails. Tests that do, or that compare two
// derivations, use Fresh.
func Derive(t testing.TB, source building.Reader) (*building.Building, *geometry.Result) {
	t.Helper()
	files := sum(t, source)
	shared.Lock()
	d := present(files)
	if d == nil {
		d = &derived{files: files}
	}
	shared.last = slices.Insert(slices.DeleteFunc(shared.last, func(other *derived) bool { return other == d }), 0, d)
	var old *derived
	if len(shared.last) > kept {
		old = shared.last[kept]
		shared.last = slices.Delete(shared.last, kept, kept+1)
	}
	shared.Unlock()
	if old != nil {
		old.look(t)
	}
	d.once.Do(func() {
		if d.b, d.r, d.err = derive(source); d.err == nil {
			d.before = d.now()
			d.ready.Store(true)
		}
	})
	if d.err != nil {
		t.Fatal(d.err)
	}
	if _, known := d.users.LoadOrStore(t, true); !known {
		t.Cleanup(func() { // without d, or a test would hold on to everything it has derived
			shared.Lock()
			d := present(files)
			shared.Unlock()
			if d != nil {
				d.users.Delete(t)
				d.look(t)
			}
		})
	}
	b, g, report := *d.b, *d.r.Geometry, *d.r.Report
	r := *d.r
	r.Geometry, r.Report = &g, &report
	return &b, &r
}

// present is the result that is kept for some files, if there is one. The caller holds the lock.
func present(files [sha256.Size]byte) *derived {
	if i := slices.IndexFunc(shared.last, func(d *derived) bool { return d.files == files }); i >= 0 {
		return shared.last[i]
	}
	return nil
}

// look fails the test when a result is not as it was derived. It runs when a test ends that has seen the result, and
// before the result is dropped.
func (d *derived) look(t testing.TB) {
	t.Helper()
	if !d.ready.Load() || d.now() == d.before {
		return
	}
	shared.Lock()
	shared.last = slices.DeleteFunc(shared.last, func(other *derived) bool { return other == d })
	shared.Unlock() // so the tests after this one are not to blame
	t.Error("a building or a geometry that several tests see was changed, by this test or one beside it; use houses.Fresh")
}

// Fresh is Derive with a result that belongs to the test alone.
func Fresh(t testing.TB, source building.Reader) (*building.Building, *geometry.Result) {
	t.Helper()
	b, r, err := derive(source)
	if err != nil {
		t.Fatal(err)
	}
	return b, r
}

func derive(source building.Reader) (*building.Building, *geometry.Result, error) {
	b, err := building.Load(context.Background(), source, building.Limits{})
	if err != nil {
		return nil, nil, err
	}
	r, err := geometry.Derive(context.Background(), b, geometry.Options{})
	if err == nil {
		err = Defect(r)
	}
	return b, r, err
}

// Defect is the first panic that cost only a part of the building. The building opens all the same, so every test that
// calls geometry.Derive itself has to ask, or a defect of the program goes by unseen.
func Defect(r *geometry.Result) error {
	if len(r.Defects) == 0 {
		return nil
	}
	return fmt.Errorf("a panic cost a part of the building: %w\n%s", r.Defects[0], r.Defects[0].Stack)
}

// Sound fails the test when there was one.
func Sound(t testing.TB, r *geometry.Result) {
	t.Helper()
	if err := Defect(r); err != nil {
		t.Fatal(err)
	}
}

// sum tells files apart, with their names.
func sum(t testing.TB, source building.Reader) (s [sha256.Size]byte) {
	t.Helper()
	names, err := source.List(context.Background(), ".")
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	for _, name := range names {
		file, err := source.Open(context.Background(), name)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		_ = file.Close()
		_, _ = fmt.Fprintf(h, "%q %d\n", name, len(data))
		_, _ = h.Write(data)
	}
	return [sha256.Size]byte(h.Sum(nil))
}

// now is a number that is another one after anything in the building or the result was changed.
func (d *derived) now() uint64 {
	w := walk{seen: map[any]bool{}}
	w.at(reflect.ValueOf(d.b))
	w.at(reflect.ValueOf(d.r))
	return w.total
}

// walk goes once through everything that other packages can reach. What a pointer leads to counts together with its
// address, and the sum does not depend on the order, so maps are no trouble.
type walk struct {
	seen  map[any]bool
	total uint64
}

const prime = 1099511628211 // of FNV-1a

func (w *walk) at(v reflect.Value) uint64 {
	h := uint64(v.Kind()) + 14695981039346656037
	add := func(x uint64) { h = (h ^ x) * prime; h ^= h >> 29 }
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return h
		}
		add(uint64(v.Pointer()))
		if p := v.Interface(); !w.seen[p] {
			w.seen[p] = true
			w.total += (h ^ w.at(v.Elem())) * prime
		}
	case reflect.Interface:
		if !v.IsNil() {
			add(w.at(v.Elem()))
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				add(w.at(v.Field(i)))
			}
		}
	case reflect.Slice, reflect.Array:
		add(uint64(v.Len()))
		for i := range v.Len() {
			add(w.at(v.Index(i)))
		}
	case reflect.Map:
		add(uint64(v.Len()))
		var entries uint64
		for each := v.MapRange(); each.Next(); {
			entries += (w.at(each.Key())*prime ^ w.at(each.Value())) * prime
		}
		add(entries)
	case reflect.String:
		for _, c := range []byte(v.String()) {
			h = (h ^ uint64(c)) * prime
		}
	case reflect.Bool:
		if v.Bool() {
			add(1)
		}
	case reflect.Float32, reflect.Float64:
		add(math.Float64bits(v.Float()))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		add(uint64(v.Int()))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		add(v.Uint())
	case reflect.Func:
	default:
		panic("nobody has said how to compare a " + v.Type().String())
	}
	return h
}
