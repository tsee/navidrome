package model

import "context"

type FederationChanges struct {
	NextCursor int64                      `json:"nextCursor"`
	Upserts    FederationChangesUpserts   `json:"upserts"`
	Deletions  FederationChangesDeletions `json:"deletions"`
}

type FederationChangesUpserts struct {
	Tracks  []MediaFile `json:"tracks,omitempty"`
	Albums  []Album     `json:"albums,omitempty"`
	Artists []Artist    `json:"artists,omitempty"`
}

type FederationChangesDeletions struct {
	Tracks  []string `json:"tracks,omitempty"`
	Albums  []string `json:"albums,omitempty"`
	Artists []string `json:"artists,omitempty"`
}

type FederationChangesRepository interface {
	GetChanges(ctx context.Context, cursor int64) (*FederationChanges, error)
	PruneTombstones(ctx context.Context, cutoff int64) (int64, error)
}
