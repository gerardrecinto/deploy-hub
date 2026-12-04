package rollout

import (
	"context"
	"sync"
)

// Sim is an in-memory Deployer for tests and the recorder: image tags per stage
// and a scriptable health per stage. Calls records the order of bump and sync.
type Sim struct {
	mu     sync.Mutex
	Tags   map[string]string
	health map[string]string
	Calls  []string
}

func NewSim() *Sim {
	return &Sim{
		Tags:   map[string]string{"dev": "v1", "staging": "v1", "prod": "v1"},
		health: map[string]string{},
	}
}

// SetHealth scripts what Health returns for a stage (default Healthy).
func (f *Sim) SetHealth(stage, h string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.health[stage] = h
}

func (f *Sim) Bump(_ context.Context, in BumpIn) (BumpOut, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	prev := f.Tags[in.Stage]
	f.Tags[in.Stage] = in.Tag
	f.Calls = append(f.Calls, "bump:"+in.Stage+":"+in.Tag)
	return BumpOut{Prev: prev, Changed: prev != in.Tag}, nil
}

func (f *Sim) Sync(_ context.Context, s string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "sync:"+s)
	return nil
}

func (f *Sim) Health(_ context.Context, s string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if h, ok := f.health[s]; ok {
		return h, nil
	}
	return "Healthy", nil
}
