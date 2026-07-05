package subsonic

import (
	"net/http"

	"github.com/navidrome/navidrome/model/id"
	"github.com/navidrome/navidrome/server/subsonic/responses"
)

func (api *Router) Ping(r *http.Request) (*responses.Subsonic, error) {
	resp := newResponse()
	if serverId, err := api.ds.Property(r.Context()).Get("server_id"); err == nil && serverId != "" {
		resp.ServerID = serverId
	} else {
		// Generate a server ID if it doesn't exist
		newId := id.NewRandom()
		_ = api.ds.Property(r.Context()).Put("server_id", newId)
		resp.ServerID = newId
	}
	return resp, nil
}

func (api *Router) GetLicense(_ *http.Request) (*responses.Subsonic, error) {
	response := newResponse()
	response.License = &responses.License{Valid: true}
	return response, nil
}
