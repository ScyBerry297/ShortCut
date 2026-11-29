package osm

import (
	"bufio"
	"bytes"
	"math"
	"os"
	"testing"
)

const fixturePBF = "../../testdata/andorra.osm.pbf"

// TestScanMatchesLibosmium decodes the committed Andorra extract and compares
// aggregate checksums with values computed independently by libosmium
// (pyosmium 4.x): node count, sum of node IDs, sum of coordinates in 1e-7
// degrees, way count, total and summed node references, highway way count
// and total tag count. Any decoding mistake (delta coding, zigzag, string
// table, granularity) changes at least one of these.
func TestScanMatchesLibosmium(t *testing.T) {
	f, err := os.Open(fixturePBF)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()

	var nodes, ways, refs, highways, tags int
	var idSum, latSum, lonSum, refSum int64
	var first *Way
	err = Scan(bufio.NewReader(f), ScanOptions{Nodes: true, Ways: true, Workers: 3}, func(b *Block) error {
		for _, n := range b.Nodes {
			nodes++
			idSum += n.ID
			latSum += int64(math.Round(n.Lat * 1e7))
			lonSum += int64(math.Round(n.Lon * 1e7))
		}
		for i := range b.Ways {
			w := &b.Ways[i]
			if first == nil {
				first = w
			}
			ways++
			refs += len(w.Refs)
			for _, r := range w.Refs {
				refSum += r
			}
			if tagMap(w.Tags).get("highway") != "" {
				highways++
			}
			tags += len(w.Tags)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	checks := []struct {
		name      string
		got, want int64
	}{
		{"nodes", int64(nodes), 69644},
		{"node id sum", idSum, 79562840945310},
		{"lat sum (1e-7 deg)", latSum, 29630403205769},
		{"lon sum (1e-7 deg)", lonSum, 1093804254870},
		{"ways", int64(ways), 2725},
		{"way refs", int64(refs), 72968},
		{"way ref sum", refSum, 83250526560871},
		{"highway ways", int64(highways), 1615},
		{"way tags", int64(tags), 7981},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d (libosmium)", c.name, c.got, c.want)
		}
	}
	if first == nil || first.ID != 6165450 || len(first.Refs) < 3 ||
		first.Refs[0] != 51110488 || first.Refs[1] != 51110489 || first.Refs[2] != 51110491 ||
		tagMap(first.Tags).get("highway") != "primary" || tagMap(first.Tags).get("oneway") != "yes" {
		t.Errorf("first way = %+v, want id 6165450 refs [51110488 51110489 51110491 ...] highway=primary oneway=yes", first)
	}
}

func TestScanDeterministicAcrossWorkerCounts(t *testing.T) {
	read := func(workers int) []int64 {
		f, err := os.Open(fixturePBF)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		var ids []int64
		if err := Scan(f, ScanOptions{Nodes: true, Ways: true, Workers: workers}, func(b *Block) error {
			for _, n := range b.Nodes {
				ids = append(ids, n.ID)
			}
			for _, w := range b.Ways {
				ids = append(ids, -w.ID)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	a, b := read(1), read(8)
	if len(a) != len(b) {
		t.Fatalf("1 worker saw %d elements, 8 workers saw %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("element %d differs between worker counts: %d vs %d", i, a[i], b[i])
		}
	}
}

func TestScanRejectsCorruptInput(t *testing.T) {
	data, err := os.ReadFile(fixturePBF)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{
		"empty":     {},
		"garbage":   []byte("this is not a pbf file at all"),
		"truncated": data[:len(data)/2],
	}
	// Flip bytes inside the first data blob's compressed payload.
	bad := bytes.Clone(data)
	for i := 400; i < 420 && i < len(bad); i++ {
		bad[i] ^= 0xff
	}
	cases["corrupted"] = bad
	for name, in := range cases {
		err := Scan(bytes.NewReader(in), ScanOptions{Nodes: true, Ways: true}, func(*Block) error { return nil })
		if err == nil {
			t.Errorf("%s: Scan returned nil error, want an error", name)
		}
	}
}

func TestScanStopsOnCallbackError(t *testing.T) {
	f, err := os.Open(fixturePBF)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	calls := 0
	sentinel := os.ErrClosed
	err = Scan(f, ScanOptions{Nodes: true}, func(*Block) error { calls++; return sentinel })
	if err != sentinel || calls != 1 {
		t.Errorf("got err=%v after %d calls, want the callback's error after 1 call", err, calls)
	}
}

func TestVarintAndZigzag(t *testing.T) {
	p := pbuf{b: []byte{0xac, 0x02, 0x01, 0x03}}
	if v, err := p.varint(); err != nil || v != 300 {
		t.Errorf("varint = %d, %v; want 300", v, err)
	}
	for in, want := range map[uint64]int64{0: 0, 1: -1, 2: 1, 3: -2, 4294967294: 2147483647} {
		if got := zigzag(in); got != want {
			t.Errorf("zigzag(%d) = %d, want %d", in, got, want)
		}
	}
	trunc := pbuf{b: []byte{0x80}}
	if _, err := trunc.varint(); err == nil {
		t.Error("truncated varint: want error")
	}
}
