package agent

import "sync"

// Context holds shared state that agents can read. Only the Coordinator
// should mutate the live Context; agents receive immutable snapshots.
type Context struct {
	mu        sync.RWMutex
	Project   ProjectState
	Memory    MemorySnapshot
	Decisions []ADR
}

// ProjectState holds the current state of the project being worked on.
type ProjectState struct {
	Name    string
	RootDir string
	Branch  string
	Files   []string
}

// MemorySnapshot holds a point-in-time view of the agent memory.
type MemorySnapshot struct {
	Entries map[string]string
}

// ADR represents an architectural decision record.
type ADR struct {
	ID     string
	Title  string
	Status string // "accepted", "proposed", "deprecated"
	Summary string
}

// ContextSnapshot is an immutable copy of the Context at a point in time.
// Agents receive this per-task to ensure consistent reads.
type ContextSnapshot struct {
	Project   ProjectState
	Memory    MemorySnapshot
	Decisions []ADR
}

// Snapshot creates an immutable copy of the current Context state.
func (c *Context) Snapshot() ContextSnapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()

	snap := ContextSnapshot{
		Project: c.Project,
		Memory: MemorySnapshot{
			Entries: make(map[string]string, len(c.Memory.Entries)),
		},
		Decisions: make([]ADR, len(c.Decisions)),
	}

	for k, v := range c.Memory.Entries {
		snap.Memory.Entries[k] = v
	}
	copy(snap.Decisions, c.Decisions)

	return snap
}

// SetProject updates the project state (coordinator only).
func (c *Context) SetProject(p ProjectState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Project = p
}

// SetMemory updates the memory snapshot (coordinator only).
func (c *Context) SetMemory(m MemorySnapshot) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Memory = m
}

// AddDecision appends an ADR (coordinator only).
func (c *Context) AddDecision(d ADR) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Decisions = append(c.Decisions, d)
}
