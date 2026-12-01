// Package memoryhistory keeps bounded, privacy-preserving memory observations.
package memoryhistory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type Options struct {
	MaxKeys, SamplesPerKey       int
	TTL, HalfLife, FlushInterval time.Duration
	MaxSnapshotBytes             int64
	Quantile, Shrinkage          float64
	MinBytes, MaxBytes           int64
	ClassPriors                  map[string]int64
	Now                          func() time.Time
}
type sample struct {
	Bytes int64        `json:"b"`
	At    int64        `json:"t"`
	OOM   bool         `json:"o,omitempty"`
	Run   *Observation `json:"r,omitempty"`
}
type entry struct {
	Class         string   `json:"c"`
	Samples       []sample `json:"s"`
	PolicyFloor   int64    `json:"pf,omitempty"`
	PolicyCeiling int64    `json:"pc,omitempty"`
}
type snapshot struct {
	Version int               `json:"version"`
	Entries map[string]*entry `json:"entries"`
}
type History struct {
	mu            sync.Mutex
	opts          Options
	path          string
	entries       map[string]*entry
	priors        map[string]int64
	dirty, closed bool
	stop, done    chan struct{}
	closeErr      error
	closeOnce     sync.Once
}

func hash(s string) string { v := sha256.Sum256([]byte(s)); return hex.EncodeToString(v[:]) }
func defaults(o Options) Options {
	if o.MaxKeys <= 0 {
		o.MaxKeys = 1024
	}
	if o.SamplesPerKey <= 0 {
		o.SamplesPerKey = 32
	}
	if o.TTL <= 0 {
		o.TTL = 7 * 24 * time.Hour
	}
	if o.HalfLife <= 0 {
		o.HalfLife = 24 * time.Hour
	}
	if o.FlushInterval <= 0 {
		o.FlushInterval = time.Minute
	}
	if o.MaxSnapshotBytes <= 0 {
		o.MaxSnapshotBytes = 8 << 20
	}
	if o.Quantile <= 0 || o.Quantile > 1 || math.IsNaN(o.Quantile) {
		o.Quantile = .95
	}
	if o.Shrinkage <= 0 || math.IsNaN(o.Shrinkage) || math.IsInf(o.Shrinkage, 0) {
		o.Shrinkage = 3
	}
	if o.MinBytes <= 0 {
		o.MinBytes = 16 << 20
	}
	if o.MaxBytes < o.MinBytes {
		o.MaxBytes = 64 << 30
	}
	if o.MaxBytes < o.MinBytes {
		o.MaxBytes = o.MinBytes
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}
func Open(path string, options Options) (*History, error) {
	h := &History{opts: defaults(options), path: path, entries: map[string]*entry{}, priors: map[string]int64{}, stop: make(chan struct{}), done: make(chan struct{})}
	for k, v := range options.ClassPriors {
		if v > 0 {
			h.priors[hash(k)] = h.clamp(v)
		}
	}
	if path != "" {
		f, err := os.Open(path)
		if err == nil {
			data, e := io.ReadAll(io.LimitReader(f, h.opts.MaxSnapshotBytes+1))
			f.Close()
			if e != nil {
				return nil, e
			}
			if int64(len(data)) > h.opts.MaxSnapshotBytes {
				return nil, errors.New("memory history snapshot exceeds limit")
			}
			var s snapshot
			if e = json.Unmarshal(data, &s); e != nil {
				return nil, e
			}
			if s.Version != 1 {
				return nil, errors.New("unsupported memory history snapshot")
			}
			for k, v := range s.Entries {
				if !validHash(k) || v == nil || !validHash(v.Class) {
					continue
				}
				if len(v.Samples) > h.opts.SamplesPerKey {
					v.Samples = v.Samples[len(v.Samples)-h.opts.SamplesPerKey:]
				}
				h.entries[k] = v
			}
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	h.prune(h.opts.Now())
	go h.loop()
	return h, nil
}
func validHash(s string) bool { b, e := hex.DecodeString(s); return e == nil && len(b) == 32 }
func (h *History) clamp(v int64) int64 {
	if v < h.opts.MinBytes {
		return h.opts.MinBytes
	}
	if v > h.opts.MaxBytes {
		return h.opts.MaxBytes
	}
	return v
}
func (h *History) prune(now time.Time) {
	cutoff := now.Add(-h.opts.TTL).UnixNano()
	for k, e := range h.entries {
		out := e.Samples[:0]
		for _, s := range e.Samples {
			if s.Bytes > 0 && s.At >= cutoff && s.At <= now.UnixNano() {
				s.Bytes = h.clamp(s.Bytes)
				out = append(out, s)
			}
		}
		e.Samples = out
		if len(out) == 0 {
			delete(h.entries, k)
			h.dirty = true
		}
	}
	for len(h.entries) > h.opts.MaxKeys {
		h.evict()
	}
}
func (h *History) evict() {
	oldest := ""
	var at int64 = math.MaxInt64
	for k, e := range h.entries {
		t := e.Samples[len(e.Samples)-1].At
		if t < at || (t == at && (oldest == "" || k < oldest)) {
			oldest = k
			at = t
		}
	}
	delete(h.entries, oldest)
	h.dirty = true
}
func (h *History) Observe(key, class string, peak int64, oom bool) {
	if key == "" || peak <= 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	now := h.opts.Now()
	h.prune(now)
	if oom {
		if peak > h.opts.MaxBytes-peak/2 {
			peak = h.opts.MaxBytes
		} else {
			peak += peak / 2
		}
	}
	peak = h.clamp(peak)
	k, c := hash(key), hash(class)
	e := h.entries[k]
	if e == nil || e.Class != c {
		if e == nil && len(h.entries) >= h.opts.MaxKeys {
			h.evict()
		}
		e = &entry{Class: c}
		h.entries[k] = e
	}
	if len(e.Samples) >= h.opts.SamplesPerKey {
		copy(e.Samples, e.Samples[1:])
		e.Samples = e.Samples[:len(e.Samples)-1]
	}
	e.Samples = append(e.Samples, sample{Bytes: peak, At: now.UnixNano(), OOM: oom})
	h.dirty = true
}

type weighted struct {
	value  int64
	weight float64
}

func quantile(a []weighted, q float64) int64 {
	if len(a) == 0 {
		return 0
	}
	sort.Slice(a, func(i, j int) bool { return a[i].value < a[j].value })
	total := 0.0
	for _, v := range a {
		total += v.weight
	}
	sum := 0.0
	for _, v := range a {
		sum += v.weight
		if sum >= q*total {
			return v.value
		}
	}
	return a[len(a)-1].value
}
func (h *History) Estimate(key, class string) int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.opts.Now()
	h.prune(now)
	k, c := hash(key), hash(class)
	own, group := []weighted{}, []weighted{}
	for ek, e := range h.entries {
		if e.Class != c {
			continue
		}
		for _, s := range e.Samples {
			w := math.Exp2(-float64(now.UnixNano()-s.At) / float64(h.opts.HalfLife))
			if w <= 0 {
				continue
			}
			if ek == k {
				own = append(own, weighted{s.Bytes, w})
			} else {
				group = append(group, weighted{s.Bytes, w})
			}
		}
	}
	prior := quantile(group, h.opts.Quantile)
	if configured := h.priors[c]; configured > prior {
		prior = configured
	}
	if prior > 0 {
		own = append(own, weighted{prior, h.opts.Shrinkage})
	}
	return quantile(own, h.opts.Quantile)
}
func (h *History) flush() error {
	h.mu.Lock()
	data, err := h.snapshotLocked()
	h.mu.Unlock()
	if err != nil || data == nil {
		return err
	}
	if err = h.writeSnapshot(data); err != nil {
		h.mu.Lock()
		h.dirty = true
		h.mu.Unlock()
	}
	return err
}
func (h *History) snapshotLocked() ([]byte, error) {
	if !h.dirty || h.path == "" {
		return nil, nil
	}
	h.prune(h.opts.Now())
	data, err := json.Marshal(snapshot{1, h.entries})
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > h.opts.MaxSnapshotBytes {
		return nil, errors.New("memory history snapshot exceeds limit")
	}
	h.dirty = false
	return data, nil
}

func (h *History) writeSnapshot(data []byte) error {
	if err := os.MkdirAll(filepath.Dir(h.path), 0700); err != nil {
		return err
	}
	// A crash can leave only one staging file alongside the last good snapshot.
	name := h.path + ".tmp"
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(name, h.path)
	}
	return err
}
func (h *History) loop() {
	defer close(h.done)
	t := time.NewTicker(h.opts.FlushInterval)
	defer t.Stop()
	for {
		select {
		case <-h.stop:
			return
		case <-t.C:
			if err := h.flush(); err != nil {
				slog.Warn("Writing memory prediction history failed", "error", err)
			}
		}
	}
}
func (h *History) Close() error {
	h.closeOnce.Do(func() {
		h.mu.Lock()
		h.closed = true
		close(h.stop)
		h.mu.Unlock()
		<-h.done
		h.closeErr = h.flush()
	})
	return h.closeErr
}
