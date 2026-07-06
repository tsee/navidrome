package nativeapi

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"

	"github.com/deluan/rest"
	"github.com/go-chi/chi/v5"
	"github.com/navidrome/navidrome/conf"
	"github.com/navidrome/navidrome/federation"
	"github.com/navidrome/navidrome/log"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/model/request"
	"github.com/navidrome/navidrome/server"
)

func (api *Router) addFederatedServerRoute(r chi.Router) {
	constructor := func(ctx context.Context) rest.Repository {
		return api.ds.Resource(ctx, model.FederatedServer{})
	}
	r.Route("/federated_server", func(r chi.Router) {
		r.Get("/", rest.GetAll(constructor))
		r.Post("/", api.createFederatedServer())
		r.Route("/{id}", func(r chi.Router) {
			r.Use(server.URLParamsMiddleware)
			r.Get("/", rest.Get(constructor))
			r.Put("/", api.updateFederatedServer())
			r.Delete("/", rest.Delete(constructor))
			r.Post("/sync", api.triggerFederatedSync())
		})
	})
}

func (api *Router) createFederatedServer() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var srv model.FederatedServer
		if err := json.NewDecoder(r.Body).Decode(&srv); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		log.Error("HELLO I AM IN CREATEFEDERATEDSERVER. srv.URL is " + srv.URL)

		if err := validateFederationURL(srv.URL); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		client := federation.NewClient(&srv)
		remoteId, err := client.Ping(r.Context())
		if err == nil && remoteId != "" {
			localId, _ := api.ds.Property(r.Context()).Get("server_id")
			log.Error("Self-federation IDs:", "remoteId", remoteId, "localId", localId)
			if localId == remoteId {
				http.Error(w, "Cannot add the local server as a federated server", http.StatusBadRequest)
				return
			}
		} else {
			log.Error("Ping failed in createFederatedServer", "error", err, "remoteId", remoteId)
		}

		err = api.ds.FederatedServer(r.Context()).Put(&srv)
		if err != nil {
			if errors.Is(err, rest.ErrPermissionDenied) {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// Automatically kick off a sync in the background
		//nolint:gosec
		go func() {
			admin, err := api.ds.User(context.Background()).FindFirstAdmin()
			var ctx context.Context
			if err == nil && admin != nil {
				ctx = request.WithUser(context.Background(), *admin)
			} else {
				ctx = request.WithUser(context.Background(), model.User{ID: "system", IsAdmin: true})
			}
			job := federation.NewSyncJob(api.ds, &srv)
			_ = job.Run(ctx)
		}()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		//nolint:gosec
		_ = json.NewEncoder(w).Encode(srv)
	}
}

func (api *Router) updateFederatedServer() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		oldSrv, err := api.ds.FederatedServer(r.Context()).FindByID(id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}

		var srv model.FederatedServer
		if err := json.NewDecoder(r.Body).Decode(&srv); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		srv.ID = id

		if srv.Token == "" {
			srv.Token = oldSrv.Token
			srv.Salt = oldSrv.Salt
		}

		if err := validateFederationURL(srv.URL); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		shouldSync := !oldSrv.Enabled && srv.Enabled

		client := federation.NewClient(&srv)
		if remoteId, err := client.Ping(r.Context()); err == nil && remoteId != "" {
			if localId, err := api.ds.Property(r.Context()).Get("server_id"); err == nil && localId == remoteId {
				http.Error(w, "Cannot update server: the target is the local server", http.StatusBadRequest)
				return
			}
		}

		err = api.ds.FederatedServer(r.Context()).Put(&srv)
		if err != nil {
			if errors.Is(err, rest.ErrPermissionDenied) {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		if shouldSync {
			go func() { //nolint:gosec
				admin, err := api.ds.User(context.Background()).FindFirstAdmin()
				var ctx context.Context
				if err == nil && admin != nil {
					ctx = request.WithUser(context.Background(), *admin)
				} else {
					ctx = request.WithUser(context.Background(), model.User{ID: "system", IsAdmin: true})
				}
				job := federation.NewSyncJob(api.ds, &srv)
				_ = job.Run(ctx)
			}()
		} else if oldSrv.Enabled && !srv.Enabled {
			// Disable = Purge
			go func() { //nolint:gosec
				admin, err := api.ds.User(context.Background()).FindFirstAdmin()
				var ctx context.Context
				if err == nil && admin != nil {
					ctx = request.WithUser(context.Background(), *admin)
				} else {
					ctx = request.WithUser(context.Background(), model.User{ID: "system", IsAdmin: true})
				}
				federation.PurgeFederatedServer(ctx, api.ds, srv.ID)

				// Reset sync cursor
				srv.LastSyncCursor = 0
				srv.SyncStatus = ""
				_ = api.ds.FederatedServer(ctx).Put(&srv)
			}()
		}

		w.Header().Set("Content-Type", "application/json")
		//nolint:gosec
		_ = json.NewEncoder(w).Encode(srv)
	}
}

func (api *Router) triggerFederatedSync() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		srv, err := api.ds.FederatedServer(r.Context()).FindByID(id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}

		admin, err := api.ds.User(r.Context()).FindFirstAdmin()
		var ctx context.Context
		if err == nil && admin != nil {
			ctx = request.WithUser(context.Background(), *admin)
		} else {
			ctx = request.WithUser(context.Background(), model.User{ID: "system", IsAdmin: true})
		}

		//nolint:gosec
		go func() {
			job := federation.NewSyncJob(api.ds, srv)
			_ = job.Run(ctx)
		}()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"syncing"}`))
	}
}

func validateFederationURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}

	if conf.Server.AllowLocalFederation {
		return nil
	}

	ips, err := net.LookupIP(u.Hostname())
	if err != nil {
		return err
	}

	for _, ip := range ips {
		if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return errors.New("federation URL resolves to a local/private IP, which is forbidden by security policy")
		}
	}

	return nil
}
