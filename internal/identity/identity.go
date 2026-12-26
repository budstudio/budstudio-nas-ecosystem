// Package identity resolves users and groups from NSS (OMV is the only
// source of identity). With CGO enabled, os/user calls getpwnam_r and
// getgrnam_r, so the same NSS stack used by Samba/PAM applies here.
package identity

import (
	"errors"
	"os/user"
	"sort"
	"sync"
	"time"
)

// ErrNotFound means the account does not exist in NSS.
var ErrNotFound = errors.New("identity: user not found")

// User is the resolved identity of an account.
type User struct {
	Name   string   `json:"name"`
	UID    string   `json:"uid"`
	Groups []string `json:"groups"`
}

type cacheEntry struct {
	user     User
	err      error
	storedAt time.Time
}

// NSS resolves identities with a small TTL cache (default 60s).
type NSS struct {
	mu      sync.Mutex
	cache   map[string]cacheEntry
	ttl     time.Duration
	maxSize int
	now     func() time.Time
}

// NewNSS returns a provider with the given cache TTL. A TTL <= 0 disables
// caching.
func NewNSS(ttl time.Duration) *NSS {
	if ttl <= 0 {
		ttl = time.Minute
	}
	return &NSS{cache: map[string]cacheEntry{}, ttl: ttl, maxSize: 4096, now: time.Now}
}

// Lookup returns the account and its supplementary group names.
func (n *NSS) Lookup(username string) (User, error) {
	if username == "" {
		return User{}, ErrNotFound
	}
	n.mu.Lock()
	if e, ok := n.cache[username]; ok && n.now().Sub(e.storedAt) < n.ttl {
		n.mu.Unlock()
		return e.user, e.err
	}
	n.mu.Unlock()

	u, err := n.lookupNSS(username)

	n.mu.Lock()
	if len(n.cache) >= n.maxSize {
		n.cache = make(map[string]cacheEntry, n.maxSize/2)
	}
	n.cache[username] = cacheEntry{user: u, err: err, storedAt: n.now()}
	n.mu.Unlock()
	return u, err
}

func (n *NSS) lookupNSS(username string) (User, error) {
	acct, err := user.Lookup(username)
	if err != nil {
		var unknown user.UnknownUserError
		if errors.As(err, &unknown) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	ids, err := acct.GroupIds()
	if err != nil {
		return User{}, err
	}
	seen := make(map[string]bool, len(ids)+1)
	groups := make([]string, 0, len(ids))
	for _, gid := range ids {
		g, err := user.LookupGroupId(gid)
		if err != nil {
			continue
		}
		if !seen[g.Name] {
			seen[g.Name] = true
			groups = append(groups, g.Name)
		}
	}
	sort.Strings(groups)
	return User{Name: acct.Username, UID: acct.Uid, Groups: groups}, nil
}

// Invalidate drops the cache entry for one user.
func (n *NSS) Invalidate(username string) {
	n.mu.Lock()
	delete(n.cache, username)
	n.mu.Unlock()
}
