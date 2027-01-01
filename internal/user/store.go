package user

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const collectionName = "users"

// Store saves users in MongoDB.
type Store struct {
	users *mongo.Collection
}

// NewStore returns a user store for the given database.
func NewStore(db *mongo.Database) *Store {
	return &Store{users: db.Collection(collectionName)}
}

// EnsureIndexes creates unique indexes for email and username.
func (s *Store) EnsureIndexes(ctx context.Context) error {
	_, err := s.users.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "email", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("users_email_unique"),
		},
		{
			Keys:    bson.D{{Key: "username", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("users_username_unique"),
		},
	})
	if err != nil {
		return fmt.Errorf("create user indexes: %w", err)
	}
	return nil
}

// Create inserts a user and returns the stored record.
func (s *Store) Create(ctx context.Context, account User) (User, error) {
	result, err := s.users.InsertOne(ctx, account)
	if mongo.IsDuplicateKeyError(err) {
		return User{}, ErrDuplicate
	}
	if err != nil {
		return User{}, fmt.Errorf("insert user: %w", err)
	}
	if id, ok := result.InsertedID.(bson.ObjectID); ok {
		account.ID = id.Hex()
	}
	return account, nil
}

// Creator persists a new user.
type Creator interface {
	Create(ctx context.Context, account User) (User, error)
}

// MemoryStore is an in-memory user store for tests.
type MemoryStore struct {
	users []User
}

// Create stores a user unless the email or username is already used.
func (s *MemoryStore) Create(_ context.Context, account User) (User, error) {
	for _, existing := range s.users {
		if existing.Email == account.Email || existing.Username == account.Username {
			return User{}, ErrDuplicate
		}
	}
	account.ID = fmt.Sprintf("%d", len(s.users)+1)
	if account.CreatedAt.IsZero() {
		account.CreatedAt = time.Now().UTC()
	}
	s.users = append(s.users, account)
	return account, nil
}
