package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Keys are named API keys, read from a directory: each file is a key, its
// name the key's name and its content the key. That is how a Kubernetes
// Secret mounts, so a key is added, rotated or revoked by changing the
// Secret; the directory is read again at most every Every.
type Keys struct {
	Dir string
	// Every is how often the directory is read again; 0 is 10 seconds.
	Every time.Duration

	mu     sync.Mutex
	loaded time.Time
	sums   map[string][32]byte // name → the key's SHA-256
}

// LoadKeys reads the keys in dir, so a directory that can't be read stops
// the UI from starting rather than refusing every pipeline.
func LoadKeys(dir string) (*Keys, error) {
	k := &Keys{Dir: dir}
	if err := k.reload(time.Now()); err != nil {
		return nil, err
	}
	return k, nil
}

// Names are the names of the keys read last, for logging.
func (k *Keys) Names() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []string
	for n := range k.sums {
		out = append(out, n)
	}
	return out
}

// errUnknownKey is a bearer that is none of the keys.
var errUnknownKey = errors.New("unknown API key")

// Authenticate accepts a request whose bearer is one of the keys.
func (k *Keys) Authenticate(r *http.Request) (Identity, error) {
	given := bearer(r)
	k.mu.Lock()
	if now := time.Now(); now.Sub(k.loaded) >= k.every() {
		// A failed read keeps the keys read last: a Secret being
		// rewritten doesn't lock every pipeline out.
		_ = k.reload(now)
	}
	sums := k.sums
	k.mu.Unlock()

	sum := sha256.Sum256([]byte(given))
	name := ""
	// Every key is compared, so the time taken says nothing of which
	// matched.
	for n, s := range sums {
		if subtle.ConstantTimeCompare(sum[:], s[:]) == 1 {
			name = n
		}
	}
	if given == "" || name == "" {
		return Identity{}, errUnknownKey
	}
	return Identity{Name: "key:" + name}, nil
}

func (k *Keys) every() time.Duration {
	if k.Every > 0 {
		return k.Every
	}
	return 10 * time.Second
}

// reload reads the directory; k.mu is held or k is not yet shared.
func (k *Keys) reload(now time.Time) error {
	k.loaded = now
	entries, err := os.ReadDir(k.Dir)
	if err != nil {
		return fmt.Errorf("reading the API keys: %w", err)
	}
	sums := map[string][32]byte{}
	for _, e := range entries {
		// A mounted Secret's ..data and timestamped directories, and
		// any other hidden file, aren't keys.
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		path := filepath.Join(k.Dir, e.Name())
		info, err := os.Stat(path) // follows the Secret's symlinks
		if err != nil || info.IsDir() {
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("reading the API key %s: %w", e.Name(), err)
		}
		if key := strings.TrimSpace(string(b)); key != "" {
			sums[e.Name()] = sha256.Sum256([]byte(key))
		}
	}
	k.sums = sums
	return nil
}
