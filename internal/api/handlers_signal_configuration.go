package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/service"
)

type signalResource[T any] struct {
	path    string
	id      func(T) string
	get     func(context.Context, string) (T, error)
	create  func(context.Context, T) error
	update  func(context.Context, T) error
	remove  func(context.Context, string) error
	prepare func(context.Context, T) (T, error)
	signal  func(T) *model.SignalDefinition
}

func (s *Server) registerSignalConfigurationRoutes() {
	signals := signalResourceHandlers(s, signalResource[model.SignalDefinition]{path: "signals", id: func(v model.SignalDefinition) string { return v.ID }, get: s.store.Signal, create: s.store.CreateSignal, update: s.store.UpdateSignal, remove: s.store.DeleteSignal, prepare: s.prepareSignal, signal: func(v model.SignalDefinition) *model.SignalDefinition { return &v }})
	profiles := signalResourceHandlers(s, signalResource[model.SignalProfile]{path: "signal-profiles", id: func(v model.SignalProfile) string { return v.ID }, get: s.store.SignalProfile, create: s.store.CreateSignalProfile, update: s.store.UpdateSignalProfile, remove: s.store.DeleteSignalProfile, prepare: func(_ context.Context, v model.SignalProfile) (model.SignalProfile, error) {
		v = model.NormalizeSignalProfile(v)
		return v, model.ValidateSignalProfile(v)
	}})
	decoders := signalResourceHandlers(s, signalResource[model.SignalDecoderProfile]{path: "signal-decoder-profiles", id: func(v model.SignalDecoderProfile) string { return v.ID }, get: s.store.SignalDecoderProfile, create: s.store.CreateSignalDecoderProfile, update: s.store.UpdateSignalDecoderProfile, remove: s.store.DeleteSignalDecoderProfile, prepare: func(_ context.Context, v model.SignalDecoderProfile) (model.SignalDecoderProfile, error) {
		return v, model.ValidateSignalDecoderProfile(v)
	}})
	s.mux.Handle("POST /api/v1/signals", s.requireAuth(signals.create))
	s.mux.Handle("PUT /api/v1/signals/{id}", s.requireAuth(signals.update))
	s.mux.Handle("DELETE /api/v1/signals/{id}", s.requireAuth(signals.remove))
	s.mux.Handle("GET /api/v1/signal-profiles/{id}", s.requireAuth(profiles.get))
	s.mux.Handle("POST /api/v1/signal-profiles", s.requireAuth(profiles.create))
	s.mux.Handle("PUT /api/v1/signal-profiles/{id}", s.requireAuth(profiles.update))
	s.mux.Handle("DELETE /api/v1/signal-profiles/{id}", s.requireAuth(profiles.remove))
	s.mux.Handle("GET /api/v1/signal-decoder-profiles/{id}", s.requireAuth(decoders.get))
	s.mux.Handle("POST /api/v1/signal-decoder-profiles", s.requireAuth(decoders.create))
	s.mux.Handle("PUT /api/v1/signal-decoder-profiles/{id}", s.requireAuth(decoders.update))
	s.mux.Handle("DELETE /api/v1/signal-decoder-profiles/{id}", s.requireAuth(decoders.remove))
	s.mux.Handle("GET /api/v1/signal-decoder-profiles", s.requireAuth(http.HandlerFunc(s.listSignalDecoderProfiles)))
	s.mux.Handle("GET /api/v1/signal-profile-presets", s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.signalReadAllowed(w, r) {
			return
		}
		writeJSON(w, 200, map[string]any{"items": []model.SignalProfile{model.SNCFBAL3Profile(), model.SNCFBAL3WithDarkProfile(), model.Decorative9Profile(), model.SNCFManoeuvre2Profile(), model.SNCFTID3Profile(), model.SNCFBAL4Profile()}})
	})))
	s.mux.Handle("GET /api/v1/signal-decoder-profile-presets", s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.signalReadAllowed(w, r) {
			return
		}
		writeJSON(w, 200, map[string]any{"items": []model.SignalDecoderProfile{model.ATtiny85TargetAProfile()}})
	})))
}

func (s *Server) prepareSignal(ctx context.Context, v model.SignalDefinition) (model.SignalDefinition, error) {
	profiles, _, decoders, err := s.store.SignalConfigurationWithDecoders(ctx)
	if err != nil {
		return v, err
	}
	v, err = model.ResolveSignalDecoderProfile(v, decoders)
	if err != nil {
		return v, err
	}
	for _, p := range profiles {
		if p.ID == v.ProfileID {
			for _, decoder := range decoders {
				if decoder.ID == v.Endpoint.DecoderProfileID {
					if err := model.ValidateSignalDecoderCompatibility(p, decoder); err != nil {
						return v, err
					}
				}
			}
			return model.NormalizeSignalDefinition(v, p)
		}
	}
	return v, fmt.Errorf("%w: unknown signal profile", model.ErrInvalidSignal)
}

func (s *Server) listSignalDecoderProfiles(w http.ResponseWriter, r *http.Request) {
	if !s.signalReadAllowed(w, r) {
		return
	}
	items, err := s.store.ListSignalDecoderProfiles(r.Context())
	if err != nil {
		writeOperationProblem(w, err, "signal_decoder_profiles_failed")
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) signalConfigureAllowed(w http.ResponseWriter, r *http.Request) bool {
	if !service.Allowed(userFrom(r).Role, service.PermissionConfigure) {
		writeOperationProblem(w, service.ErrPermissionDenied, "permission_denied")
		return false
	}
	return true
}

func (s *Server) applySignalConfiguration(ctx context.Context, id string, next *model.SignalDefinition, apply func() error) error {
	s.configurationMu.Lock()
	defer s.configurationMu.Unlock()
	if runtime := s.signals.Load(); runtime != nil {
		return runtime.ApplySignalConfiguration(ctx, id, next, apply)
	}
	return apply()
}

type signalHandlers struct{ get, create, update, remove http.HandlerFunc }

func signalResourceHandlers[T any](s *Server, ops signalResource[T]) signalHandlers {
	get := func(w http.ResponseWriter, r *http.Request) {
		if !s.signalReadAllowed(w, r) {
			return
		}
		value, err := ops.get(r.Context(), r.PathValue("id"))
		if err != nil {
			writeOperationProblem(w, err, "signal_resource_not_found")
			return
		}
		writeJSON(w, 200, value)
	}
	write := func(create bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !s.signalConfigureAllowed(w, r) {
				return
			}
			var value T
			if !decodeJSON(w, r, &value) {
				return
			}
			id := ops.id(value)
			if !create && id != r.PathValue("id") {
				writeProblem(w, 400, "validation_failed", "body id must match path id")
				return
			}
			if !create {
				if _, err := ops.get(r.Context(), id); err != nil {
					writeOperationProblem(w, err, "signal_resource_not_found")
					return
				}
			}
			value, err := ops.prepare(r.Context(), value)
			if err != nil {
				writeOperationProblem(w, err, "signal_configuration_invalid")
				return
			}
			retireID := ""
			var next *model.SignalDefinition
			if !create && ops.signal != nil {
				retireID = id
				next = ops.signal(value)
			}
			err = s.applySignalConfiguration(r.Context(), retireID, next, func() error {
				changed := true
				if !create {
					old, err := ops.get(r.Context(), id)
					if err != nil {
						return err
					}
					a, err := json.Marshal(old)
					if err != nil {
						return err
					}
					b, err := json.Marshal(value)
					if err != nil {
						return err
					}
					changed = !bytes.Equal(a, b)
				}
				var err error
				if create {
					err = ops.create(r.Context(), value)
				} else {
					err = ops.update(r.Context(), value)
				}
				if err == nil && changed {
					operation := "updated"
					if create {
						operation = "created"
					}
					s.events.Publish("signal.configuration.changed", model.SignalConfigurationChanged{Resource: ops.path, ID: id, Operation: operation})
				}
				return err
			})
			if err != nil {
				writeOperationProblem(w, err, "signal_configuration_failed")
				return
			}
			status := http.StatusOK
			if create {
				status = http.StatusCreated
			}
			writeJSON(w, status, value)
		}
	}
	remove := func(w http.ResponseWriter, r *http.Request) {
		if !s.signalConfigureAllowed(w, r) {
			return
		}
		id := r.PathValue("id")
		if _, err := ops.get(r.Context(), id); err != nil {
			writeOperationProblem(w, err, "signal_resource_not_found")
			return
		}
		retireID := ""
		if ops.signal != nil {
			retireID = id
		}
		if err := s.applySignalConfiguration(r.Context(), retireID, nil, func() error {
			if err := ops.remove(r.Context(), id); err != nil {
				return err
			}
			s.events.Publish("signal.configuration.changed", model.SignalConfigurationChanged{Resource: ops.path, ID: id, Operation: "deleted"})
			return nil
		}); err != nil {
			writeOperationProblem(w, err, "signal_configuration_failed")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
	return signalHandlers{get: get, create: write(true), update: write(false), remove: remove}
}
