package core

import (
	"context"
	"net/http"
)

// Module defines a pluggable local monitoring capability hosted by LocalMonitor.
// Future modules (system performance, broader network telemetry, custom probes)
// implement this interface and register with the core Registry.
type Module interface {
	ID() string
	Name() string
	Description() string
	RegisterRoutes(mux *http.ServeMux)
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
	Health() map[string]any
}

// ModuleMeta describes an installed module for the /api/modules discovery endpoint.
type ModuleMeta struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Health      map[string]any `json:"health"`
}

// Registry manages the lifecycle of all registered local monitoring modules.
type Registry struct {
	modules []Module
}

func NewRegistry() *Registry {
	return &Registry{}
}

func (r *Registry) Register(m Module) {
	r.modules = append(r.modules, m)
}

func (r *Registry) Modules() []Module {
	return r.modules
}

func (r *Registry) MountAll(mux *http.ServeMux) {
	for _, m := range r.modules {
		m.RegisterRoutes(mux)
	}
}

func (r *Registry) StartAll(ctx context.Context) error {
	for _, m := range r.modules {
		if err := m.Start(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (r *Registry) StopAll(ctx context.Context) {
	for i := len(r.modules) - 1; i >= 0; i-- {
		_ = r.modules[i].Stop(ctx)
	}
}

func (r *Registry) Snapshot() []ModuleMeta {
	out := make([]ModuleMeta, 0, len(r.modules))
	for _, m := range r.modules {
		out = append(out, ModuleMeta{
			ID:          m.ID(),
			Name:        m.Name(),
			Description: m.Description(),
			Health:      m.Health(),
		})
	}
	return out
}
