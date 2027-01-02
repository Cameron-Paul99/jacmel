package user

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/Cameron-Paul99/jacmel/internal/auth"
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

type indexSpec struct {
	name   string
	key    string
	unique bool
	sparse bool
}

var userIndexes = []indexSpec{
	{name: "users_email_unique", key: "email", unique: true, sparse: true},
	{name: "users_username_unique", key: "username", unique: true, sparse: true},
	{name: "users_google_subject_unique", key: "google_subject", unique: true, sparse: true},
	{name: "users_apple_subject_unique", key: "apple_subject", unique: true, sparse: true},
}

// EnsureIndexes creates unique indexes for login identifiers.
// Email and username are sparse so Google and Apple users can omit them.
func (s *Store) EnsureIndexes(ctx context.Context) error {
	existing, err := s.listIndexes(ctx)
	if err != nil {
		return err
	}
	for _, spec := range userIndexes {
		if current, ok := existing[spec.name]; ok {
			if current.unique == spec.unique && current.sparse == spec.sparse && current.key == spec.key {
				continue
			}
			if err := s.users.Indexes().DropOne(ctx, spec.name); err != nil && !indexNotFound(err) {
				return fmt.Errorf("drop user index %s: %w", spec.name, err)
			}
		}
		_, err := s.users.Indexes().CreateOne(ctx, mongo.IndexModel{
			Keys:    bson.D{{Key: spec.key, Value: 1}},
			Options: options.Index().SetUnique(spec.unique).SetSparse(spec.sparse).SetName(spec.name),
		})
		if err != nil {
			current, listErr := s.listIndexes(ctx)
			if listErr == nil {
				if got, ok := current[spec.name]; ok && got.unique == spec.unique && got.sparse == spec.sparse && got.key == spec.key {
					continue
				}
			}
			return fmt.Errorf("create user index %s: %w", spec.name, err)
		}
	}
	return nil
}

type listedIndex struct {
	key    string
	unique bool
	sparse bool
}

func (s *Store) listIndexes(ctx context.Context) (map[string]listedIndex, error) {
	cursor, err := s.users.Indexes().List(ctx)
	if namespaceMissing(err) {
		return map[string]listedIndex{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list user indexes: %w", err)
	}
	defer cursor.Close(ctx)

	var docs []bson.M
	if err := cursor.All(ctx, &docs); err != nil {
		if namespaceMissing(err) {
			return map[string]listedIndex{}, nil
		}
		return nil, fmt.Errorf("read user indexes: %w", err)
	}

	indexes := make(map[string]listedIndex, len(docs))
	for _, doc := range docs {
		name, _ := doc["name"].(string)
		if name == "" || name == "_id_" {
			continue
		}
		indexes[name] = listedIndex{
			key:    indexKey(doc["key"]),
			unique: boolValue(doc["unique"]),
			sparse: boolValue(doc["sparse"]),
		}
	}
	return indexes, nil
}

func indexKey(value any) string {
	switch keys := value.(type) {
	case bson.D:
		if len(keys) == 1 {
			return keys[0].Key
		}
	case bson.M:
		for key := range keys {
			return key
		}
	case map[string]any:
		for key := range keys {
			return key
		}
	}
	return ""
}

func boolValue(value any) bool {
	flag, _ := value.(bool)
	return flag
}

func indexNotFound(err error) bool {
	var command mongo.CommandError
	return errors.As(err, &command) && command.HasErrorCode(27)
}

func namespaceMissing(err error) bool {
	var command mongo.CommandError
	return errors.As(err, &command) && command.HasErrorCode(26)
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

// UpsertIdentity creates or updates the user for a verified Google or Apple login.
func (s *Store) UpsertIdentity(ctx context.Context, identity auth.Identity, now time.Time) (User, error) {
	account, found, err := s.findBySubject(ctx, identity)
	if err != nil {
		return User{}, err
	}
	identity.Email = NormalizeEmail(identity.Email)
	if !found {
		account, found, err = s.findLinkableEmail(ctx, identity)
		if err != nil {
			return User{}, err
		}
	}
	if found {
		return s.saveIdentity(ctx, account, identity, now)
	}

	account = User{}
	if err := account.ApplyIdentity(identity, now); err != nil {
		return User{}, err
	}
	created, err := s.Create(ctx, account)
	if errors.Is(err, ErrDuplicate) {
		return s.reloadAfterDuplicate(ctx, identity, now)
	}
	if err != nil {
		return User{}, err
	}
	created.RememberLogin(identity)
	return created, nil
}

func (s *Store) findLinkableEmail(ctx context.Context, identity auth.Identity) (User, bool, error) {
	if identity.Email == "" || !identity.EmailVerified {
		return User{}, false, nil
	}
	account, found, err := s.findByEmail(ctx, identity.Email)
	if err != nil || !found {
		return User{}, false, err
	}
	if !account.CanLinkEmail(identity) {
		return User{}, false, ErrConflict
	}
	return account, true, nil
}

func (s *Store) saveIdentity(ctx context.Context, account User, identity auth.Identity, now time.Time) (User, error) {
	identity, err := s.emailForLogin(ctx, account, identity)
	if err != nil {
		return User{}, err
	}
	before := account
	if err := account.ApplyIdentity(identity, now); err != nil {
		return User{}, err
	}
	saved, err := s.setFields(ctx, account.ID, identityFields(before, account))
	if errors.Is(err, ErrDuplicate) && identity.Email != "" && identity.Email != before.Email {
		identity.Email = ""
		account = before
		if applyErr := account.ApplyIdentity(identity, now); applyErr != nil {
			return User{}, applyErr
		}
		saved, err = s.setFields(ctx, account.ID, identityFields(before, account))
	}
	if err != nil {
		return User{}, err
	}
	saved.RememberLogin(identity)
	return saved, nil
}

// emailForLogin drops a verified provider email that another account already owns.
// The existing subject can still sign in, and the stored email stays unchanged.
func (s *Store) emailForLogin(ctx context.Context, account User, identity auth.Identity) (auth.Identity, error) {
	email := NormalizeEmail(identity.Email)
	if !identity.EmailVerified || email == "" || email == account.Email {
		return identity, nil
	}
	owner, found, err := s.findByEmail(ctx, email)
	if err != nil {
		return auth.Identity{}, err
	}
	if found && owner.ID != account.ID {
		identity.Email = ""
	}
	return identity, nil
}

func (s *Store) reloadAfterDuplicate(ctx context.Context, identity auth.Identity, now time.Time) (User, error) {
	account, found, err := s.findBySubject(ctx, identity)
	if err != nil {
		return User{}, err
	}
	if !found {
		account, found, err = s.findLinkableEmail(ctx, identity)
		if err != nil {
			return User{}, err
		}
	}
	if !found {
		return User{}, ErrDuplicate
	}
	return s.saveIdentity(ctx, account, identity, now)
}

// FindByID returns the user with the given id.
func (s *Store) FindByID(ctx context.Context, id string) (User, bool, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return User{}, false, nil
	}
	return s.findOne(ctx, bson.M{"_id": objectID})
}

// UpdateProfile sets the given username, birth date, or both.
// Other stored fields are left unchanged.
func (s *Store) UpdateProfile(ctx context.Context, id string, patch ProfilePatch, now time.Time) (User, error) {
	set, err := patch.fields(now)
	if err != nil {
		return User{}, err
	}
	return s.setFields(ctx, id, bson.M(set))
}

// RequestPermission records that the app asked this user for a device permission.
func (s *Store) RequestPermission(ctx context.Context, id, name string, now time.Time) (User, error) {
	if !ValidPermission(name) {
		return User{}, fmt.Errorf("%w: unknown permission", ErrInvalid)
	}
	requestedAt := now.UTC()
	return s.setFields(ctx, id, bson.M{
		"permissions." + name + ".status":       PermissionRequested,
		"permissions." + name + ".requested_at": requestedAt,
		"updated_at":                            requestedAt,
	})
}

// FindByLogin returns the user for a username or email address.
func (s *Store) FindByLogin(ctx context.Context, login string) (User, bool, error) {
	login = strings.TrimSpace(login)
	if login == "" {
		return User{}, false, nil
	}
	if strings.Contains(login, "@") {
		return s.findByEmail(ctx, NormalizeEmail(login))
	}
	return s.findOne(ctx, bson.M{"username": login})
}

func (s *Store) findBySubject(ctx context.Context, identity auth.Identity) (User, bool, error) {
	field, ok := subjectField(identity.Provider)
	if !ok || identity.Subject == "" {
		return User{}, false, fmt.Errorf("identity is missing provider or subject")
	}
	return s.findOne(ctx, bson.M{field: identity.Subject})
}

func (s *Store) findByEmail(ctx context.Context, email string) (User, bool, error) {
	return s.findOne(ctx, bson.M{"email": email})
}

func (s *Store) findOne(ctx context.Context, filter bson.M) (User, bool, error) {
	var raw bson.Raw
	err := s.users.FindOne(ctx, filter).Decode(&raw)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, fmt.Errorf("find user: %w", err)
	}
	account, err := decodeUser(raw)
	if err != nil {
		return User{}, false, err
	}
	return account, true, nil
}

func (s *Store) setFields(ctx context.Context, id string, set bson.M) (User, error) {
	objectID, err := bson.ObjectIDFromHex(strings.TrimSpace(id))
	if err != nil {
		return User{}, ErrNotFound
	}
	var raw bson.Raw
	err = s.users.FindOneAndUpdate(
		ctx,
		bson.M{"_id": objectID},
		bson.M{"$set": set},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&raw)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return User{}, ErrNotFound
	}
	if mongo.IsDuplicateKeyError(err) {
		return User{}, ErrDuplicate
	}
	if err != nil {
		return User{}, fmt.Errorf("update user: %w", err)
	}
	return decodeUser(raw)
}

func identityFields(before, after User) bson.M {
	set := bson.M{"updated_at": after.UpdatedAt}
	if after.Email != "" && after.Email != before.Email {
		set["email"] = after.Email
	}
	if after.EmailVerified != before.EmailVerified {
		set["email_verified"] = after.EmailVerified
	}
	if after.Name != "" && after.Name != before.Name {
		set["name"] = after.Name
	}
	if after.GivenName != "" && after.GivenName != before.GivenName {
		set["given_name"] = after.GivenName
	}
	if after.FamilyName != "" && after.FamilyName != before.FamilyName {
		set["family_name"] = after.FamilyName
	}
	if after.Picture != "" && after.Picture != before.Picture {
		set["picture"] = after.Picture
	}
	if after.Locale != "" && after.Locale != before.Locale {
		set["locale"] = after.Locale
	}
	if after.PrivateEmail && !before.PrivateEmail {
		set["private_email"] = true
	}
	if after.GoogleSubject != "" && after.GoogleSubject != before.GoogleSubject {
		set["google_subject"] = after.GoogleSubject
	}
	if after.AppleSubject != "" && after.AppleSubject != before.AppleSubject {
		set["apple_subject"] = after.AppleSubject
	}
	return set
}

func decodeUser(raw bson.Raw) (User, error) {
	var account User
	if err := bson.Unmarshal(raw, &account); err != nil {
		return User{}, fmt.Errorf("decode user: %w", err)
	}
	var id struct {
		ID bson.ObjectID `bson:"_id"`
	}
	if err := bson.Unmarshal(raw, &id); err != nil {
		return User{}, fmt.Errorf("decode user id: %w", err)
	}
	account.ID = id.ID.Hex()
	return account, nil
}

func subjectField(provider string) (string, bool) {
	switch provider {
	case "google":
		return "google_subject", true
	case "apple":
		return "apple_subject", true
	default:
		return "", false
	}
}

// Creator persists a new user.
type Creator interface {
	Create(ctx context.Context, account User) (User, error)
}

// Accounts stores password signups, password sign-in, and Google or Apple logins.
type Accounts interface {
	Creator
	UpsertIdentity(ctx context.Context, identity auth.Identity, now time.Time) (User, error)
	FindByLogin(ctx context.Context, login string) (User, bool, error)
	FindByID(ctx context.Context, id string) (User, bool, error)
	UpdateProfile(ctx context.Context, id string, patch ProfilePatch, now time.Time) (User, error)
	RequestPermission(ctx context.Context, id, name string, now time.Time) (User, error)
}

// MemoryStore is an in-memory user store for tests.
type MemoryStore struct {
	users []User
}

// Create stores a user unless the email or username is already used.
func (s *MemoryStore) Create(_ context.Context, account User) (User, error) {
	for _, existing := range s.users {
		if account.Email != "" && existing.Email == account.Email {
			return User{}, ErrDuplicate
		}
		if account.Username != "" && existing.Username == account.Username {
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

// UpsertIdentity creates or updates the user for a verified Google or Apple login.
func (s *MemoryStore) UpsertIdentity(ctx context.Context, identity auth.Identity, now time.Time) (User, error) {
	identity.Email = NormalizeEmail(identity.Email)
	index := s.indexBySubject(identity)
	if index < 0 && identity.Email != "" && identity.EmailVerified {
		index = s.indexByEmail(identity.Email)
		if index >= 0 && !s.users[index].CanLinkEmail(identity) {
			return User{}, ErrConflict
		}
	}
	if index >= 0 {
		account := s.users[index]
		identity = s.emailForLogin(account, identity)
		if err := account.ApplyIdentity(identity, now); err != nil {
			return User{}, err
		}
		account.RememberLogin(identity)
		s.users[index] = account
		return account, nil
	}

	account := User{}
	if err := account.ApplyIdentity(identity, now); err != nil {
		return User{}, err
	}
	return s.Create(ctx, account)
}

// FindByID returns the user with the given id.
func (s *MemoryStore) FindByID(_ context.Context, id string) (User, bool, error) {
	for _, account := range s.users {
		if account.ID == id {
			return account, true, nil
		}
	}
	return User{}, false, nil
}

// UpdateProfile sets the given username, birth date, or both.
// Other stored fields are left unchanged.
func (s *MemoryStore) UpdateProfile(_ context.Context, id string, patch ProfilePatch, now time.Time) (User, error) {
	if _, err := patch.fields(now); err != nil {
		return User{}, err
	}
	index := -1
	for i, existing := range s.users {
		if existing.ID == id {
			index = i
			continue
		}
		if patch.Username != nil && existing.Username == *patch.Username {
			return User{}, ErrDuplicate
		}
	}
	if index < 0 {
		return User{}, ErrNotFound
	}
	account := s.users[index]
	if patch.Username != nil {
		account.Username = *patch.Username
	}
	if patch.BirthDate != nil {
		account.BirthDate = *patch.BirthDate
	}
	account.UpdatedAt = now.UTC()
	s.users[index] = account
	return account, nil
}

// RequestPermission records that the app asked this user for a device permission.
func (s *MemoryStore) RequestPermission(_ context.Context, id, name string, now time.Time) (User, error) {
	for i, account := range s.users {
		if account.ID != id {
			continue
		}
		if err := account.RequestPermission(name, now); err != nil {
			return User{}, err
		}
		s.users[i] = account
		return account, nil
	}
	return User{}, ErrNotFound
}

// FindByLogin returns the user for a username or email address.
func (s *MemoryStore) FindByLogin(_ context.Context, login string) (User, bool, error) {
	login = strings.TrimSpace(login)
	if login == "" {
		return User{}, false, nil
	}
	for _, account := range s.users {
		if strings.Contains(login, "@") {
			if account.Email == NormalizeEmail(login) {
				return account, true, nil
			}
			continue
		}
		if account.Username == login {
			return account, true, nil
		}
	}
	return User{}, false, nil
}

func (s *MemoryStore) indexBySubject(identity auth.Identity) int {
	for i, account := range s.users {
		switch identity.Provider {
		case "google":
			if account.GoogleSubject == identity.Subject {
				return i
			}
		case "apple":
			if account.AppleSubject == identity.Subject {
				return i
			}
		}
	}
	return -1
}

func (s *MemoryStore) emailForLogin(account User, identity auth.Identity) auth.Identity {
	email := NormalizeEmail(identity.Email)
	if !identity.EmailVerified || email == "" || email == account.Email {
		return identity
	}
	if index := s.indexByEmail(email); index >= 0 && s.users[index].ID != account.ID {
		identity.Email = ""
	}
	return identity
}

func (s *MemoryStore) indexByEmail(email string) int {
	for i, account := range s.users {
		if account.Email == email {
			return i
		}
	}
	return -1
}

// Stored returns a copy of the in-memory users.
func (s *MemoryStore) Stored() []User {
	out := make([]User, len(s.users))
	copy(out, s.users)
	return out
}
