package model

import "time"

type FederatedServer struct {
	ID             string     `structs:"id" json:"id"`
	Name           string     `structs:"name" json:"name"`
	URL            string     `structs:"url" json:"url"`
	Username       string     `structs:"username" json:"username"`
	Token          string     `structs:"token" json:"token"`
	Salt           string     `structs:"salt" json:"salt"`
	Password       string     `structs:"-" json:"password,omitempty"`
	LastSync       *time.Time `structs:"last_sync" json:"lastSync"`
	LastSyncCursor int64      `structs:"last_sync_cursor" json:"lastSyncCursor"`
	SyncStatus     string     `structs:"sync_status" json:"syncStatus"`
	ErrorMessage   string     `structs:"error_message" json:"errorMessage"`
	Enabled        bool       `structs:"enabled" json:"enabled"`
	CreatedAt      time.Time  `structs:"created_at" json:"createdAt"`
	UpdatedAt      time.Time  `structs:"updated_at" json:"updatedAt"`
}

type FederatedServerRepository interface {
	ResourceRepository
	FindAll() ([]*FederatedServer, error)
	FindByID(id string) (*FederatedServer, error)
	Put(*FederatedServer, ...string) error
	Delete(id string) error
}
