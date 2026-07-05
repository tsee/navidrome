package federation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/navidrome/navidrome/conf"
	"github.com/navidrome/navidrome/model"
)

type Client struct {
	server *model.FederatedServer
	client *http.Client
}

func NewClient(server *model.FederatedServer) *Client {
	return &Client{
		server: server,
		client: &http.Client{Timeout: conf.Server.FederationTimeout},
	}
}

func (c *Client) buildURL(endpoint string, params url.Values) (string, error) {
	u, err := url.Parse(c.server.URL)
	if err != nil {
		return "", err
	}
	u.Path = "/rest/" + endpoint + ".view"

	q := u.Query()
	q.Set("u", c.server.Username)
	if c.server.Token != "" {
		q.Set("t", c.server.Token)
		q.Set("s", c.server.Salt)
	} else {
		isLocalhost := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "[::1]"
		if u.Scheme != "https" && !isLocalhost {
			return "", errors.New("refusing to transmit cleartext password over non-HTTPS connection")
		}
		q.Set("p", c.server.Password)
	}
	q.Set("v", "1.16.1")
	q.Set("c", "navidrome-federation")
	q.Set("f", "json")

	for k, v := range params {
		for _, val := range v {
			q.Add(k, val)
		}
	}

	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (c *Client) do(ctx context.Context, endpoint string, params url.Values, out any) error {
	reqUrl, err := c.buildURL(endpoint, params)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqUrl, nil)
	if err != nil {
		return err
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	var wrapper struct {
		SubsonicResponse struct {
			Status  string `json:"status"`
			Version string `json:"version"`
			Error   *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		} `json:"subsonic-response"`
	}

	// We decode into an unmarshaler map first so we can extract both wrapper and actual data
	wrapper.SubsonicResponse.Error = nil // to prevent nil pointer issues if not present

	// decode everything as map to check subsonic-response
	var fullResponse map[string]json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&fullResponse); err != nil {
		return err
	}

	subsonicRaw, ok := fullResponse["subsonic-response"]
	if !ok {
		return fmt.Errorf("missing subsonic-response field")
	}

	if err := json.Unmarshal(subsonicRaw, &wrapper.SubsonicResponse); err != nil {
		return err
	}

	if wrapper.SubsonicResponse.Status == "failed" {
		if wrapper.SubsonicResponse.Error != nil {
			return fmt.Errorf("subsonic error %d: %s", wrapper.SubsonicResponse.Error.Code, wrapper.SubsonicResponse.Error.Message)
		}
		return fmt.Errorf("subsonic error (unknown)")
	}

	return json.Unmarshal(subsonicRaw, out)
}

func (c *Client) Ping(ctx context.Context) (string, error) {
	var res struct {
		ServerID string `json:"serverId"`
	}
	err := c.do(ctx, "ping", nil, &res)
	return res.ServerID, err
}

// RemoteArtist represents an artist in the Subsonic API response
type RemoteArtist struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// RemoteIndex represents an index letter in getIndexes
type RemoteIndex struct {
	Name   string         `json:"name"`
	Artist []RemoteArtist `json:"artist"`
}

// GetIndexes fetches all artists from the remote server
func (c *Client) GetIndexes(ctx context.Context) ([]RemoteIndex, error) {
	var res struct {
		Indexes struct {
			Index []RemoteIndex `json:"index"`
		} `json:"indexes"`
	}
	err := c.do(ctx, "getIndexes", nil, &res)
	return res.Indexes.Index, err
}

func (c *Client) GetFederationChanges(ctx context.Context, cursor int64) (*model.FederationChanges, error) {
	u, err := c.buildURL("getFederationChanges", url.Values{
		"cursor": {strconv.FormatInt(cursor, 10)},
	})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusGone {
		return nil, errors.New("410 Gone")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	var changes model.FederationChanges
	if err := json.NewDecoder(resp.Body).Decode(&changes); err != nil {
		return nil, err
	}

	return &changes, nil
}

// RemoteAlbum represents an album or song under a music directory
type RemoteChild struct {
	ID         string `json:"id"`
	IsDir      bool   `json:"isDir"`
	Title      string `json:"title"`
	Name       string `json:"name"`
	Album      string `json:"album"`
	Artist     string `json:"artist"`
	Track      int    `json:"track"`
	Year       int    `json:"year"`
	Genre      string `json:"genre"`
	Duration   int    `json:"duration"`
	Suffix     string `json:"suffix"`
	BitRate    int    `json:"bitRate"`
	DiscNumber int    `json:"discNumber"`
}

// GetMusicDirectory fetches the children of a given directory (artist -> albums, album -> tracks)
func (c *Client) GetMusicDirectory(ctx context.Context, id string) ([]RemoteChild, error) {
	var res struct {
		Directory struct {
			Child []RemoteChild `json:"child"`
		} `json:"directory"`
	}
	params := url.Values{}
	params.Set("id", id)
	err := c.do(ctx, "getMusicDirectory", params, &res)
	return res.Directory.Child, err
}

// Stream fetches the original media file as a stream
func (c *Client) Stream(ctx context.Context, id string) (io.ReadCloser, int64, error) {
	reqUrl, err := c.BuildStreamURL(ctx, id)
	if err != nil {
		return nil, 0, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqUrl, nil)
	if err != nil {
		return nil, 0, err
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, err
	}

	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, 0, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	return resp.Body, resp.ContentLength, nil
}

// BuildStreamURL generates an authenticated URL to stream a remote track
func (c *Client) BuildStreamURL(ctx context.Context, id string) (string, error) {
	params := url.Values{}
	params.Set("id", id)
	return c.buildURL("stream", params)
}

// GetCoverArt fetches the cover art for an album or artist
func (c *Client) GetCoverArt(ctx context.Context, id string, size int) (io.ReadCloser, error) {
	params := url.Values{}
	params.Set("id", id)
	if size > 0 {
		params.Set("size", strconv.Itoa(size))
	}

	reqUrl, err := c.buildURL("getCoverArt", params)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqUrl, nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	return resp.Body, nil
}
