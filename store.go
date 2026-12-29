package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/saree-lehenga-rental-manager/internal/rental"
)

// Store keeps the append-only register in memory and on disk in one plain JSON
// file. There is no database and no server. Writes go to a temporary file in
// the same directory and are then renamed over the old one, so a crash, a full
// disk or a closed laptop leaves the previous good file intact rather than half
// of a new one. Memory changes only after the file is safely written.
type Store struct {
	mu     sync.RWMutex
	path   string
	ledger *rental.Ledger
}

// OpenStore loads the data file, or starts an empty register if there is not
// one yet. It refuses an empty or unreadable file rather than opening it as a
// fresh register, because doing the latter would hide the loss of a day's
// bookings behind a reassuring blank screen.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, ledger: rental.New()}

	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or delete the file to start a new register", absolute)
	}
	loaded := rental.New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not a register this tool wrote: %w", absolute, err)
	}
	loaded.Normalise()
	s.ledger = loaded
	return s, nil
}

// Path is where the data file lives, printed at startup and shown in the
// interface so the owner always knows which file they are editing.
func (s *Store) Path() string { return s.path }

// Read runs fn against the ledger under a read lock. fn must not keep the
// pointer or change anything behind it.
func (s *Store) Read(fn func(l *rental.Ledger)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.ledger)
}

// Append adds one entry: it copies the ledger, appends (which validates, hashes
// and chains the entry), saves the copy, and only then makes it the ledger. A
// failed save leaves memory and disk both as they were.
func (s *Store) Append(e rental.Entry) (rental.Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := s.copy()
	if err != nil {
		return rental.Entry{}, err
	}
	saved, err := next.Append(e)
	if err != nil {
		return rental.Entry{}, err
	}
	if err := s.save(next); err != nil {
		return rental.Entry{}, err
	}
	s.ledger = next
	return saved, nil
}

// UpdateSettings changes the shop-wide defaults the same safe way. Settings are
// not part of the hashed chain — they only pre-fill new entries — so they are
// the one thing this tool lets you change in place.
func (s *Store) UpdateSettings(fn func(st *rental.Settings) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := s.copy()
	if err != nil {
		return err
	}
	if err := fn(&next.Settings); err != nil {
		return err
	}
	next.Normalise()
	if err := s.save(next); err != nil {
		return err
	}
	s.ledger = next
	return nil
}

// copy deep-copies the ledger through JSON so a failed operation cannot leave a
// half-changed register in memory.
func (s *Store) copy() (*rental.Ledger, error) {
	raw, err := json.Marshal(s.ledger)
	if err != nil {
		return nil, fmt.Errorf("could not copy the register: %w", err)
	}
	next := rental.New()
	if err := json.Unmarshal(raw, next); err != nil {
		return nil, fmt.Errorf("could not copy the register: %w", err)
	}
	next.Normalise()
	return next, nil
}

// save writes the data file atomically: a temporary file in the same directory,
// flushed to disk, then renamed over the target, owner-readable only.
func (s *Store) save(l *rental.Ledger) error {
	raw, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the register: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	// The register holds customers' names and the deposits held for them. It is
	// readable by its owner and nobody else.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
