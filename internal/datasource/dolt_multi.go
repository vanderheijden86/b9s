package datasource

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/vanderheijden86/b9s/pkg/debug"
	"github.com/vanderheijden86/b9s/pkg/model"
)

// MultiDoltReader loads issues from multiple Dolt databases on the same server.
// Each database gets its own DoltReader (separate connection).
type MultiDoltReader struct {
	readers map[string]*DoltReader // database name -> reader
	dbNames []string               // ordered list of database names
	mu      sync.RWMutex
}

// DoltDBInfo holds connection info for one Dolt database, extracted from a project.
type DoltDBInfo struct {
	Name     string // database name (e.g., "LP_Team")
	Host     string // e.g., "db.example.com"
	Port     int    // e.g., 3306
	User     string // e.g., "root"
	Database string // e.g., "LP_Team"
	// Passwordless marks a proxied-server store; see DataSource.Passwordless.
	Passwordless bool
}

// DiscoverDoltDBs scans all project paths and returns Dolt database info for each
// project that has a Dolt server backend. Non-Dolt projects are skipped.
func DiscoverDoltDBs(projectPaths map[string]string) []DoltDBInfo {
	var dbs []DoltDBInfo
	for name, projPath := range projectPaths {
		// A project without a checkout has no metadata to read, and an empty
		// path would resolve .beads against the working directory.
		if projPath == "" {
			continue
		}
		beadsDir := filepath.Join(projPath, ".beads")
		sources, err := discoverDoltSources(beadsDir, DiscoveryOptions{})
		if err != nil || len(sources) == 0 {
			continue
		}
		s := sources[0]
		dbs = append(dbs, DoltDBInfo{
			Name:         name,
			Host:         s.Path, // already "host:port"
			User:         s.User,
			Database:     s.Database,
			Passwordless: s.Passwordless,
		})
	}
	return dbs
}

// NewMultiDoltReader creates readers for each Dolt database.
// Databases that fail to connect are logged and skipped.
func NewMultiDoltReader(dbs []DoltDBInfo) (*MultiDoltReader, error) {
	readers := make(map[string]*DoltReader, len(dbs))
	var dbNames []string

	for _, db := range dbs {
		source := DataSource{
			Type:         SourceTypeDolt,
			Path:         db.Host,
			Database:     db.Database,
			User:         db.User,
			Passwordless: db.Passwordless,
		}
		reader, err := NewDoltReader(source)
		if err != nil {
			debug.Log("multi-dolt: skip %s/%s: %v", db.Host, db.Database, err)
			continue
		}
		// Several checkouts can name the same database. The last successful
		// connection owns the slot, even if a later login fails.
		if previous := readers[db.Database]; previous != nil {
			previous.Close()
		} else {
			dbNames = append(dbNames, db.Database)
		}
		readers[db.Database] = reader
		debug.Log("multi-dolt: connected to %s/%s", db.Host, db.Database)
	}

	if len(readers) == 0 {
		return nil, fmt.Errorf("no Dolt databases reachable")
	}

	return &MultiDoltReader{
		readers: readers,
		dbNames: dbNames,
	}, nil
}

// LoadAllIssues loads issues from all connected databases concurrently.
// Returns a merged slice. Each issue's SourceRepo is set to the database name
// for identification. A database whose comments query failed keeps its
// issues in the merged result (the rest of the load is complete); its error
// is joined into the returned error so the caller can show a note instead of
// dropping the database entirely (bd-t8j5.18). A database that genuinely
// failed to load is still dropped, as before.
func (m *MultiDoltReader) LoadAllIssues() ([]model.Issue, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	type result struct {
		db     string
		issues []model.Issue
		err    error
	}

	ch := make(chan result, len(m.readers))
	for db, reader := range m.readers {
		go func(db string, r *DoltReader) {
			issues, err := r.LoadIssues()
			ch <- result{db: db, issues: issues, err: err}
		}(db, reader)
	}

	var all []model.Issue
	var failures []string
	var commentErrs []error
	for range m.readers {
		res := <-ch
		if res.err != nil && !errors.Is(res.err, ErrCommentsUnavailable) {
			debug.Log("multi-dolt: load %s failed: %v", res.db, res.err)
			failures = append(failures, fmt.Sprintf("%s: %v", res.db, res.err))
			continue
		}
		if res.err != nil {
			debug.Log("multi-dolt: comments unavailable for %s: %v", res.db, res.err)
			commentErrs = append(commentErrs, fmt.Errorf("%s: %w", res.db, res.err))
		}
		// Tag each issue with its source database
		for i := range res.issues {
			if res.issues[i].SourceRepo == "" {
				res.issues[i].SourceRepo = res.db
			}
		}
		all = append(all, res.issues...)
		debug.Log("multi-dolt: loaded %d issues from %s", len(res.issues), res.db)
	}

	debug.Log("multi-dolt: total %d issues from %d databases (%d failures, %d comments errors)",
		len(all), len(m.readers)-len(failures), len(failures), len(commentErrs))

	return all, errors.Join(commentErrs...)
}

// GetDatabaseHashes returns the working-set content hash for each database.
func (m *MultiDoltReader) GetDatabaseHashes() map[string]string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	hashes := make(map[string]string, len(m.readers))
	for db, reader := range m.readers {
		hash, err := reader.GetDatabaseHash()
		if err != nil {
			continue
		}
		hashes[db] = hash
	}
	return hashes
}

// DBNames returns the list of connected database names.
func (m *MultiDoltReader) DBNames() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.dbNames
}

// Close closes all readers.
func (m *MultiDoltReader) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, reader := range m.readers {
		reader.Close()
	}
	m.readers = nil
}
