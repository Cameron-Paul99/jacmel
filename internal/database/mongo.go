package database

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const (
	defaultDatabase = "jacmel"
	connectTimeout  = 10 * time.Second
)

// Client is a connected MongoDB handle.
type Client struct {
	client *mongo.Client
	dbName string
}

// Connect opens a MongoDB client from MONGO_URI and confirms the server responds.
func Connect(ctx context.Context, uri string) (*Client, error) {
	if strings.TrimSpace(uri) == "" {
		return nil, fmt.Errorf("MONGO_URI is required")
	}

	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetConnectTimeout(connectTimeout))
	if err != nil {
		return nil, fmt.Errorf("connect mongodb: %w", err)
	}

	db := &Client{client: client, dbName: databaseName(uri)}
	pingCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	if err := db.Ping(pingCtx); err != nil {
		_ = db.Close(context.Background())
		return nil, err
	}
	return db, nil
}

// Ping checks that MongoDB is reachable.
func (c *Client) Ping(ctx context.Context) error {
	if c == nil || c.client == nil {
		return fmt.Errorf("mongodb is not connected")
	}
	if err := c.client.Ping(ctx, readpref.Primary()); err != nil {
		return fmt.Errorf("ping mongodb: %w", err)
	}
	return nil
}

// Database returns the database named in MONGO_URI, or jacmel when the URI has no database.
func (c *Client) Database() *mongo.Database {
	return c.client.Database(c.dbName)
}

// Name is the database selected for this connection.
func (c *Client) Name() string {
	if c == nil {
		return ""
	}
	return c.dbName
}

// Close disconnects the MongoDB client.
func (c *Client) Close(ctx context.Context) error {
	if c == nil || c.client == nil {
		return nil
	}
	return c.client.Disconnect(ctx)
}

func databaseName(uri string) string {
	parsed, err := url.Parse(uri)
	if err != nil {
		return defaultDatabase
	}
	name := strings.Trim(parsed.Path, "/")
	if name == "" {
		return defaultDatabase
	}
	return name
}
