package rental

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Ledger is the whole register: the shop settings and the append-only log of
// entries, chained by hash. It is the on-disk shape too.
type Ledger struct {
	Settings Settings `json:"settings"`
	Entries  []Entry  `json:"entries"`
}

// New starts an empty register with the default settings.
func New() *Ledger {
	return &Ledger{Settings: DefaultSettings(), Entries: []Entry{}}
}

// Normalise fills in anything a hand-written or older file left out, without
// touching the hashes — the chain is verified separately.
func (l *Ledger) Normalise() {
	l.Settings.Normalise()
	if l.Entries == nil {
		l.Entries = []Entry{}
	}
}

// contentHash is the sha256 of the entry's canonical form: every field except
// the hash itself, including the version tag and the previous hash. Because the
// version is inside the hash, a later build that adds a field keeps old entries
// verifying under the version they were written with.
func (e Entry) contentHash() string {
	c := e
	c.Hash = ""
	raw, _ := json.Marshal(c) // struct marshalling is deterministic in field order
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Append validates an entry, stamps it with its sequence, version, recorded
// time and the hash of the entry before it, and adds it. The log only grows.
func (l *Ledger) Append(e Entry) (Entry, error) {
	if err := e.validate(); err != nil {
		return Entry{}, err
	}
	e.Seq = len(l.Entries) + 1
	e.Version = EntryVersion
	if strings.TrimSpace(e.RecordedAt) == "" {
		e.RecordedAt = time.Now().UTC().Format(time.RFC3339)
	}
	e.PrevHash = ""
	if n := len(l.Entries); n > 0 {
		e.PrevHash = l.Entries[n-1].Hash
	}
	e.Hash = e.contentHash()
	l.Entries = append(l.Entries, e)
	return e, nil
}

// Integrity is the result of re-walking the chain.
type Integrity struct {
	OK       bool   `json:"ok"`
	Entries  int    `json:"entries"`
	BrokenAt int    `json:"brokenAt"` // the seq where it first breaks, 0 when intact
	Message  string `json:"message"`
}

// Verify re-walks the chain and names the first entry whose stored hash does not
// match its content, or that does not chain to the entry before it. This is the
// proof behind the word "tamper-evident": altering any serialised entry, or
// removing one from the middle, is caught and located.
func (l *Ledger) Verify() Integrity {
	prev := ""
	for i, e := range l.Entries {
		if e.Seq != i+1 {
			return Integrity{Entries: len(l.Entries), BrokenAt: e.Seq,
				Message: fmt.Sprintf("entry at position %d is out of sequence (an entry was removed or reordered)", i+1)}
		}
		if e.PrevHash != prev {
			return Integrity{Entries: len(l.Entries), BrokenAt: e.Seq,
				Message: fmt.Sprintf("entry %d does not follow from the one before it", e.Seq)}
		}
		if e.Hash != e.contentHash() {
			return Integrity{Entries: len(l.Entries), BrokenAt: e.Seq,
				Message: fmt.Sprintf("entry %d has been altered since it was written", e.Seq)}
		}
		prev = e.Hash
	}
	return Integrity{OK: true, Entries: len(l.Entries), Message: "The register chain is intact."}
}
