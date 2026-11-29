// Package osm turns an OpenStreetMap PBF extract into a drivable road graph.
//
// The package has three layers:
//
//   - pbf.go: a minimal, dependency-free reader for the OSM PBF format. It
//     decodes only what routing needs (node coordinates, way node lists and
//     way tags) and decodes blocks in parallel while delivering them in file
//     order, so the output is deterministic.
//   - tags.go: the road rules (which ways are drivable, one-way handling,
//     maxspeed parsing, default speeds, edge weights). Each rule is a small
//     pure function with a table-driven test.
//   - build.go: the two-pass pipeline (ways first, then the coordinates of
//     only the referenced nodes), edge generation, ID compaction, and the
//     restriction to the largest strongly connected component.
//
// Why a custom PBF reader instead of github.com/paulmach/osm: the format
// subset we need is small (a length-prefixed sequence of zlib-compressed
// protobuf messages), a hand-written decoder keeps the module free of
// third-party dependencies, and decoding the protobuf wire format directly
// avoids materialising objects (relations, metadata, node tags) that routing
// never uses. The reader is cross-checked against libosmium in tests via a
// committed real extract.
package osm

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"runtime"
	"sync"
)

// Limits from the OSM PBF specification.
const (
	maxBlobHeaderSize = 64 * 1024
	maxBlobSize       = 32 * 1024 * 1024
)

// Node is an OSM node with its coordinates in degrees.
type Node struct {
	ID       int64
	Lat, Lon float64
}

// Tag is one key=value pair.
type Tag struct {
	Key, Value string
}

// Way is an OSM way: an ordered list of node references plus tags.
type Way struct {
	ID   int64
	Refs []int64
	Tags []Tag
}

// Block holds the decoded contents of one PBF data block.
type Block struct {
	Nodes []Node
	Ways  []Way
}

// ScanOptions selects which element kinds are decoded. Skipping a kind
// saves the decode work (decompression still happens for every block).
type ScanOptions struct {
	Nodes   bool
	Ways    bool
	Workers int // decode goroutines; <= 0 means runtime.NumCPU()
}

// ---- protobuf wire-format decoding ----

const (
	wireVarint  = 0
	wireFixed64 = 1
	wireBytes   = 2
	wireFixed32 = 5
)

var errTruncated = errors.New("osm: truncated protobuf message")

// pbuf is a cursor over a protobuf-encoded message.
type pbuf struct {
	b []byte
	i int
}

func (p *pbuf) done() bool { return p.i >= len(p.b) }

func (p *pbuf) varint() (uint64, error) {
	var x uint64
	var s uint
	for n := 0; n < 10; n++ {
		if p.i >= len(p.b) {
			return 0, errTruncated
		}
		c := p.b[p.i]
		p.i++
		if c < 0x80 {
			return x | uint64(c)<<s, nil
		}
		x |= uint64(c&0x7f) << s
		s += 7
	}
	return 0, errors.New("osm: varint overflow")
}

func (p *pbuf) key() (field int, wt int, err error) {
	k, err := p.varint()
	if err != nil {
		return 0, 0, err
	}
	return int(k >> 3), int(k & 7), nil
}

func (p *pbuf) bytes() ([]byte, error) {
	n, err := p.varint()
	if err != nil {
		return nil, err
	}
	if n > uint64(len(p.b)-p.i) {
		return nil, errTruncated
	}
	b := p.b[p.i : p.i+int(n)]
	p.i += int(n)
	return b, nil
}

func (p *pbuf) skip(wt int) error {
	switch wt {
	case wireVarint:
		_, err := p.varint()
		return err
	case wireFixed64:
		if len(p.b)-p.i < 8 {
			return errTruncated
		}
		p.i += 8
	case wireBytes:
		_, err := p.bytes()
		return err
	case wireFixed32:
		if len(p.b)-p.i < 4 {
			return errTruncated
		}
		p.i += 4
	default:
		return fmt.Errorf("osm: unsupported wire type %d", wt)
	}
	return nil
}

func zigzag(v uint64) int64 { return int64(v>>1) ^ -int64(v&1) }

// readInts appends the values of a (normally packed) repeated integer field.
// Non-packed encoding (one varint per key) is accepted too, as the protobuf
// spec requires. If signed is true, values are zigzag-decoded (sint64).
func readInts(p *pbuf, wt int, signed bool, dst []int64) ([]int64, error) {
	conv := func(v uint64) int64 {
		if signed {
			return zigzag(v)
		}
		return int64(v)
	}
	if wt == wireVarint {
		v, err := p.varint()
		if err != nil {
			return dst, err
		}
		return append(dst, conv(v)), nil
	}
	if wt != wireBytes {
		return dst, fmt.Errorf("osm: unexpected wire type %d for repeated integer", wt)
	}
	b, err := p.bytes()
	if err != nil {
		return dst, err
	}
	q := pbuf{b: b}
	for !q.done() {
		v, err := q.varint()
		if err != nil {
			return dst, err
		}
		dst = append(dst, conv(v))
	}
	return dst, nil
}

// ---- file framing ----

type rawBlob struct {
	typ  string
	data []byte // the encoded Blob message
}

// readRawBlob reads one BlobHeader + Blob pair. It returns io.EOF at a clean
// end of file.
func readRawBlob(r io.Reader) (rawBlob, error) {
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		if err == io.EOF {
			return rawBlob{}, io.EOF
		}
		return rawBlob{}, fmt.Errorf("osm: reading blob header length: %w", err)
	}
	hlen := binary.BigEndian.Uint32(lenBuf[:])
	if hlen == 0 || hlen > maxBlobHeaderSize {
		return rawBlob{}, fmt.Errorf("osm: blob header size %d out of range", hlen)
	}
	hdr := make([]byte, hlen)
	if _, err := io.ReadFull(r, hdr); err != nil {
		return rawBlob{}, fmt.Errorf("osm: reading blob header: %w", err)
	}
	var typ string
	var dataSize int64 = -1
	p := pbuf{b: hdr}
	for !p.done() {
		f, wt, err := p.key()
		if err != nil {
			return rawBlob{}, err
		}
		switch {
		case f == 1 && wt == wireBytes:
			b, err := p.bytes()
			if err != nil {
				return rawBlob{}, err
			}
			typ = string(b)
		case f == 3 && wt == wireVarint:
			v, err := p.varint()
			if err != nil {
				return rawBlob{}, err
			}
			dataSize = int64(v)
		default:
			if err := p.skip(wt); err != nil {
				return rawBlob{}, err
			}
		}
	}
	if dataSize < 0 || dataSize > maxBlobSize {
		return rawBlob{}, fmt.Errorf("osm: blob data size %d missing or out of range", dataSize)
	}
	data := make([]byte, dataSize)
	if _, err := io.ReadFull(r, data); err != nil {
		return rawBlob{}, fmt.Errorf("osm: reading blob: %w", err)
	}
	return rawBlob{typ: typ, data: data}, nil
}

// decompress decodes a Blob message into its uncompressed payload.
// Only raw and zlib blobs are supported; these are what Geofabrik, BBBike
// and osmium produce by default.
func decompress(blob []byte) ([]byte, error) {
	p := pbuf{b: blob}
	var raw, zdata []byte
	var rawSize int64 = -1
	for !p.done() {
		f, wt, err := p.key()
		if err != nil {
			return nil, err
		}
		switch {
		case f == 1 && wt == wireBytes:
			if raw, err = p.bytes(); err != nil {
				return nil, err
			}
		case f == 2 && wt == wireVarint:
			v, err := p.varint()
			if err != nil {
				return nil, err
			}
			rawSize = int64(v)
		case f == 3 && wt == wireBytes:
			if zdata, err = p.bytes(); err != nil {
				return nil, err
			}
		case f >= 4 && f <= 7:
			return nil, fmt.Errorf("osm: blob compression field %d (lzma/bzip2/lz4/zstd) is not supported; recompress with osmium using zlib", f)
		default:
			if err := p.skip(wt); err != nil {
				return nil, err
			}
		}
	}
	if raw != nil {
		return raw, nil
	}
	if zdata == nil {
		return nil, errors.New("osm: blob has no data")
	}
	if rawSize < 0 || rawSize > maxBlobSize {
		return nil, fmt.Errorf("osm: blob raw size %d missing or out of range", rawSize)
	}
	zr, err := zlib.NewReader(bytes.NewReader(zdata))
	if err != nil {
		return nil, fmt.Errorf("osm: zlib: %w", err)
	}
	out := make([]byte, rawSize)
	if _, err := io.ReadFull(zr, out); err != nil {
		return nil, fmt.Errorf("osm: zlib: %w", err)
	}
	return out, nil
}

// checkHeader verifies that every required feature in the OSMHeader block
// is one this reader implements.
func checkHeader(data []byte) error {
	p := pbuf{b: data}
	for !p.done() {
		f, wt, err := p.key()
		if err != nil {
			return err
		}
		if f == 4 && wt == wireBytes {
			b, err := p.bytes()
			if err != nil {
				return err
			}
			switch s := string(b); s {
			case "OsmSchema-V0.6", "DenseNodes":
			default:
				return fmt.Errorf("osm: unsupported required feature %q", s)
			}
			continue
		}
		if err := p.skip(wt); err != nil {
			return err
		}
	}
	return nil
}

// ---- primitive block decoding ----

// decodeBlock decodes an OSMData PrimitiveBlock.
func decodeBlock(data []byte, opt ScanOptions) (*Block, error) {
	var strTab []byte
	var groups [][]byte
	gran := int64(100)
	var latOff, lonOff int64
	p := pbuf{b: data}
	for !p.done() {
		f, wt, err := p.key()
		if err != nil {
			return nil, err
		}
		switch {
		case f == 1 && wt == wireBytes:
			if strTab, err = p.bytes(); err != nil {
				return nil, err
			}
		case f == 2 && wt == wireBytes:
			g, err := p.bytes()
			if err != nil {
				return nil, err
			}
			groups = append(groups, g)
		case (f == 17 || f == 19 || f == 20) && wt == wireVarint:
			v, err := p.varint()
			if err != nil {
				return nil, err
			}
			switch f {
			case 17:
				gran = int64(int32(v))
			case 19:
				latOff = int64(v)
			case 20:
				lonOff = int64(v)
			}
		default:
			if err := p.skip(wt); err != nil {
				return nil, err
			}
		}
	}

	var strs []string
	if opt.Ways {
		var err error
		if strs, err = decodeStringTable(strTab); err != nil {
			return nil, err
		}
	}
	coord := func(off, v int64) float64 { return 1e-9 * float64(off+gran*v) }

	blk := &Block{}
	for _, g := range groups {
		q := pbuf{b: g}
		for !q.done() {
			f, wt, err := q.key()
			if err != nil {
				return nil, err
			}
			switch {
			case f == 1 && wt == wireBytes && opt.Nodes:
				b, err := q.bytes()
				if err != nil {
					return nil, err
				}
				n, err := decodeNode(b)
				if err != nil {
					return nil, err
				}
				blk.Nodes = append(blk.Nodes, Node{ID: n[0], Lat: coord(latOff, n[1]), Lon: coord(lonOff, n[2])})
			case f == 2 && wt == wireBytes && opt.Nodes:
				b, err := q.bytes()
				if err != nil {
					return nil, err
				}
				if blk.Nodes, err = decodeDense(b, blk.Nodes, func(lat, lon int64) (float64, float64) {
					return coord(latOff, lat), coord(lonOff, lon)
				}); err != nil {
					return nil, err
				}
			case f == 3 && wt == wireBytes && opt.Ways:
				b, err := q.bytes()
				if err != nil {
					return nil, err
				}
				w, err := decodeWay(b, strs)
				if err != nil {
					return nil, err
				}
				blk.Ways = append(blk.Ways, w)
			default:
				if err := q.skip(wt); err != nil {
					return nil, err
				}
			}
		}
	}
	return blk, nil
}

func decodeStringTable(b []byte) ([]string, error) {
	var out []string
	p := pbuf{b: b}
	for !p.done() {
		f, wt, err := p.key()
		if err != nil {
			return nil, err
		}
		if f == 1 && wt == wireBytes {
			s, err := p.bytes()
			if err != nil {
				return nil, err
			}
			out = append(out, string(s))
			continue
		}
		if err := p.skip(wt); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// decodeNode returns id, raw lat, raw lon of a non-dense Node message.
func decodeNode(b []byte) ([3]int64, error) {
	var out [3]int64
	p := pbuf{b: b}
	for !p.done() {
		f, wt, err := p.key()
		if err != nil {
			return out, err
		}
		if (f == 1 || f == 8 || f == 9) && wt == wireVarint {
			v, err := p.varint()
			if err != nil {
				return out, err
			}
			switch f {
			case 1:
				out[0] = zigzag(v)
			case 8:
				out[1] = zigzag(v)
			case 9:
				out[2] = zigzag(v)
			}
			continue
		}
		if err := p.skip(wt); err != nil {
			return out, err
		}
	}
	return out, nil
}

func decodeDense(b []byte, dst []Node, conv func(lat, lon int64) (float64, float64)) ([]Node, error) {
	var ids, lats, lons []int64
	p := pbuf{b: b}
	for !p.done() {
		f, wt, err := p.key()
		if err != nil {
			return dst, err
		}
		switch f {
		case 1:
			ids, err = readInts(&p, wt, true, ids)
		case 8:
			lats, err = readInts(&p, wt, true, lats)
		case 9:
			lons, err = readInts(&p, wt, true, lons)
		default:
			err = p.skip(wt)
		}
		if err != nil {
			return dst, err
		}
	}
	if len(lats) != len(ids) || len(lons) != len(ids) {
		return dst, fmt.Errorf("osm: dense nodes have %d ids, %d lats, %d lons", len(ids), len(lats), len(lons))
	}
	var id, lat, lon int64
	for i := range ids {
		id += ids[i]
		lat += lats[i]
		lon += lons[i]
		la, lo := conv(lat, lon)
		dst = append(dst, Node{ID: id, Lat: la, Lon: lo})
	}
	return dst, nil
}

func decodeWay(b []byte, strs []string) (Way, error) {
	var w Way
	var keys, vals, refs []int64
	p := pbuf{b: b}
	for !p.done() {
		f, wt, err := p.key()
		if err != nil {
			return w, err
		}
		switch {
		case f == 1 && wt == wireVarint:
			v, err := p.varint()
			if err != nil {
				return w, err
			}
			w.ID = int64(v)
		case f == 2:
			keys, err = readInts(&p, wt, false, keys)
		case f == 3:
			vals, err = readInts(&p, wt, false, vals)
		case f == 8:
			refs, err = readInts(&p, wt, true, refs)
		default:
			err = p.skip(wt)
		}
		if err != nil {
			return w, err
		}
	}
	if len(keys) != len(vals) {
		return w, fmt.Errorf("osm: way %d has %d keys but %d values", w.ID, len(keys), len(vals))
	}
	w.Tags = make([]Tag, len(keys))
	for i := range keys {
		k, v := keys[i], vals[i]
		if k < 0 || v < 0 || int(k) >= len(strs) || int(v) >= len(strs) {
			return w, fmt.Errorf("osm: way %d tag index out of string table range", w.ID)
		}
		w.Tags[i] = Tag{Key: strs[k], Value: strs[v]}
	}
	var acc int64
	for i := range refs {
		acc += refs[i]
		refs[i] = acc
	}
	w.Refs = refs
	return w, nil
}

// ---- parallel scanning ----

type job struct {
	blob rawBlob
	res  chan jobResult
}

type jobResult struct {
	blk *Block
	err error
}

// Scan reads a PBF stream and calls fn once per data block, in file order.
// Decompression and decoding run on opt.Workers goroutines; fn is always
// called from the calling goroutine, so it needs no locking. Scan stops at
// the first error from the file or from fn.
func Scan(r io.Reader, opt ScanOptions, fn func(*Block) error) error {
	workers := opt.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	jobs := make(chan *job)
	ordered := make(chan *job, 2*workers) // bounds memory: at most this many blobs in flight
	done := make(chan struct{})
	var readErr error

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				data, err := decompress(j.blob.data)
				var blk *Block
				if err == nil {
					blk, err = decodeBlock(data, opt)
				}
				j.res <- jobResult{blk, err}
			}
		}()
	}

	go func() {
		defer close(ordered)
		defer close(jobs)
		sawHeader := false
		for {
			b, err := readRawBlob(r)
			if err == io.EOF {
				if !sawHeader {
					readErr = errors.New("osm: file has no OSMHeader block")
				}
				return
			}
			if err != nil {
				readErr = err
				return
			}
			switch b.typ {
			case "OSMHeader":
				data, err := decompress(b.data)
				if err == nil {
					err = checkHeader(data)
				}
				if err != nil {
					readErr = err
					return
				}
				sawHeader = true
				continue
			case "OSMData":
			default:
				continue // unknown blob types must be skipped per the spec
			}
			j := &job{blob: b, res: make(chan jobResult, 1)}
			select {
			case ordered <- j:
			case <-done:
				return
			}
			select {
			case jobs <- j:
			case <-done:
				return
			}
		}
	}()

	var err error
	for j := range ordered {
		if err != nil {
			continue // drain so the producer can exit
		}
		res := <-j.res
		if res.err != nil {
			err = res.err
		} else if ferr := fn(res.blk); ferr != nil {
			err = ferr
		}
		if err != nil {
			close(done)
		}
	}
	wg.Wait()
	if err != nil {
		return err
	}
	return readErr
}
