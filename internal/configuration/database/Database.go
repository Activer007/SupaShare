package database

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Activer007/SupaShare/internal/blobreclaim"
	"github.com/Activer007/SupaShare/internal/configuration/database/dbabstraction"
	"github.com/Activer007/SupaShare/internal/configuration/database/dbcache"
	"github.com/Activer007/SupaShare/internal/helper"
	"github.com/Activer007/SupaShare/internal/models"
	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/uploadquota"
)

var db dbabstraction.Database

// Connect establishes a connection to the database and creates the table structure, if necessary
func Connect(config models.DbConnection) {
	var err error
	dbcache.Init()
	db, err = dbabstraction.GetNew(config)
	if err != nil {
		panic(err)
	}
}

// ParseUrl converts a database URL to a models.DbConnection struct
func ParseUrl(dbUrl string, mustExist bool) (models.DbConnection, error) {
	if dbUrl == "" {
		return models.DbConnection{}, errors.New("dbUrl is empty")
	}
	u, err := url.Parse(dbUrl)
	if err != nil {
		return models.DbConnection{}, fmt.Errorf("unsupported database URL - expected format is: type://username:password@server: %v", err)
	}
	result := models.DbConnection{}
	switch strings.ToLower(u.Scheme) {
	case "sqlite":
		result.Type = dbabstraction.TypeSqlite
		result.HostUrl = strings.TrimPrefix(dbUrl, "sqlite://")
		if mustExist {
			exist, errEx := helper.FileExists(result.HostUrl)
			if errEx != nil {
				return models.DbConnection{}, errEx
			}
			if !exist {
				return models.DbConnection{}, fmt.Errorf("file %s does not exist\n", result.HostUrl)
			}
		}
	case "redis":
		result.Type = dbabstraction.TypeRedis
		result.HostUrl = u.Host
	default:
		return models.DbConnection{}, fmt.Errorf("unsupported database type: %s\n", dbUrl)
	}

	query := u.Query()

	result.Username = u.User.Username()
	result.Password, _ = u.User.Password()
	result.RedisUseSsl = query.Has("ssl")
	result.RedisPrefix = query.Get("prefix")

	return result, nil
}

// Migrate copies a database to a new location
func Migrate(configOld, configNew models.DbConnection) {
	helper.Check(MigrateChecked(context.Background(), configOld, configNew))
}

// MigrateChecked is an offline copy into an empty current-version destination.
// It preflights both stores before copying any records. A failed copy leaves the
// source intact; its partial destination must be discarded before retrying.
func MigrateChecked(ctx context.Context, configOld, configNew models.DbConnection) error {
	if ctx == nil {
		return uploadquota.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if configOld == configNew {
		return uploadquota.ErrConflict
	}
	dbOld, err := dbabstraction.GetNew(configOld)
	if err != nil {
		return err
	}
	defer dbOld.Close()
	if dbOld.GetDbVersion() > dbOld.GetSchemaVersion() {
		return uploadquota.ErrSchema
	}
	files := dbOld.GetAllMetadata()
	if _, err := uploadquota.Measure(files); err != nil {
		return fmt.Errorf("%w: invalid source metadata", uploadquota.ErrInvalid)
	}
	// Read even an older schema: a partial upgrade may already have live
	// reservations. Only a genuinely absent old-format structure is empty.
	quotaVersion, candidateVersion := 16, 17
	if dbOld.GetType() == dbabstraction.TypeRedis {
		quotaVersion, candidateVersion = 9, 10
	}
	ledger, err := dbOld.ReadUploadQuota(ctx)
	if err != nil {
		if dbOld.GetDbVersion() >= quotaVersion || !errors.Is(err, uploadquota.ErrNotFound) {
			return err
		}
		ledger = uploadquota.EmptyLedger()
	}
	if ledger.HasOutstanding() {
		return uploadquota.ErrConflict
	}
	// A legacy source may predate the candidate structure. A current or partial
	// structure must be read successfully; never silently drop retry anchors.
	candidates, err := dbOld.ReadBlobCandidates(ctx)
	if err != nil {
		if dbOld.GetDbVersion() >= candidateVersion || !errors.Is(err, uploadquota.ErrNotFound) {
			return err
		}
		candidates = nil
	}
	notificationVersion := 25
	if dbOld.GetType() == dbabstraction.TypeRedis {
		notificationVersion = 17
	}
	notifications, err := dbOld.ReadNotificationState(ctx)
	if err != nil {
		if dbOld.GetDbVersion() >= notificationVersion || !errors.Is(err, uploadquota.ErrNotFound) {
			return err
		}
		notifications = notifystate.Empty()
	}
	// Pending notification work is not portable between stores.
	if notifications.HasOutstanding() {
		return uploadquota.ErrConflict
	}
	deliveryVersion := 19
	if dbOld.GetType() == dbabstraction.TypeRedis {
		deliveryVersion = 11
	}
	deliveries, err := dbOld.ReadAllDeliveries(ctx)
	if err != nil {
		if dbOld.GetDbVersion() >= deliveryVersion || !errors.Is(err, uploadquota.ErrNotFound) {
			return err
		}
		deliveries = nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	oidcVersion := 20
	if dbOld.GetType() == dbabstraction.TypeRedis {
		oidcVersion = 12
	}
	identities, err := dbOld.ListOIDCIdentities()
	if err != nil {
		if dbOld.GetDbVersion() >= oidcVersion || !errors.Is(err, uploadquota.ErrNotFound) {
			return err
		}
		identities = nil
	}
	for _, identity := range identities {
		user, ok, err := dbOld.GetOIDCUser(identity.Issuer, identity.Subject)
		if err != nil {
			return err
		}
		if !ok || user.Id != identity.UserID {
			return models.ErrOIDCInvalidIdentity
		}
	}
	dbNew, err := dbabstraction.GetNew(configNew)
	if err != nil {
		return err
	}
	defer dbNew.Close()
	if dbNew.GetDbVersion() != dbNew.GetSchemaVersion() {
		return uploadquota.ErrSchema
	}
	if err := dbNew.CheckEmptyForMigration(ctx); err != nil {
		return err
	}

	apiKeys := dbOld.GetAllApiKeys()
	for _, apiKey := range apiKeys {
		if err := ctx.Err(); err != nil {
			return err
		}
		dbNew.SaveApiKey(apiKey)
	}
	users := dbOld.GetAllUsers()
	for _, user := range users {
		if err := ctx.Err(); err != nil {
			return err
		}
		dbNew.SaveUser(user, false)
		dbNew.SaveEnd2EndInfo(dbOld.GetEnd2EndInfo(user.Id), user.Id)
	}
	for _, identity := range identities {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := dbNew.BindOIDCIdentity(identity.Issuer, identity.Subject, identity.UserID); err != nil {
			return err
		}
	}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		dbNew.SaveMetaData(file)
		if file.HotlinkId != "" {
			dbNew.SaveHotlink(file)
		}
	}
	requests := dbOld.GetAllFileRequests()
	for _, request := range requests {
		if err := ctx.Err(); err != nil {
			return err
		}
		dbNew.SaveFileRequest(request)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, delivery := range deliveries {
		inserted, err := dbNew.InsertDelivery(ctx, delivery)
		if err != nil {
			return err
		}
		if !inserted {
			return uploadquota.ErrConflict
		}
	}
	if err := dbNew.ImportUploadQuota(ctx, ledger); err != nil {
		return err
	}
	// The destination may reuse IDs of deleted accounts: never carry over
	// bindings or subscriptions that do not belong to a migrated account.
	existing := make(map[int]bool, len(users))
	for _, user := range users {
		existing[user.Id] = true
	}
	notifystate.ForgetMissingUsers(&notifications, existing)
	if !notifystate.IsEmpty(notifications) {
		if err := dbNew.ImportNotificationState(ctx, notifications); err != nil {
			return err
		}
	}
	return dbNew.ImportBlobCandidates(ctx, candidates)
}

// ReadNotificationState returns the persisted notification document.
func ReadNotificationState(ctx context.Context) (notifystate.State, error) {
	if ctx == nil {
		return notifystate.State{}, uploadquota.ErrInvalid
	}
	if db == nil {
		return notifystate.State{}, uploadquota.ErrSchema
	}
	return db.ReadNotificationState(ctx)
}

// ApplyNotificationState atomically applies a side-effect free mutation to the
// notification document. mutate may run more than once and must only report a
// change when the document has to be written.
func ApplyNotificationState(ctx context.Context, mutate func(*notifystate.State) (bool, error)) error {
	if ctx == nil || mutate == nil {
		return uploadquota.ErrInvalid
	}
	if db == nil {
		return uploadquota.ErrSchema
	}
	return db.ApplyNotificationState(ctx, mutate)
}

// ApplyUploadQuota delegates a server-owned command to the provider's atomic
// reservation/metadata transaction. It does not admit an HTTP upload itself.
func ApplyUploadQuota(ctx context.Context, change uploadquota.Change) (uploadquota.Reservation, error) {
	return db.ApplyUploadQuota(ctx, change)
}

func ReadUploadQuota(ctx context.Context) (uploadquota.Ledger, error) { return db.ReadUploadQuota(ctx) }

// ReadUserUploadUsage reads one owner's logical metadata charge. It does not
// expose reservations or make an admission decision for a subsequent upload.
func ReadUserUploadUsage(ctx context.Context, userID int) (uploadquota.Usage, error) {
	if ctx == nil || userID <= 0 {
		return uploadquota.Usage{}, uploadquota.ErrInvalid
	}
	if db == nil {
		return uploadquota.Usage{}, uploadquota.ErrSchema
	}
	return db.ReadUserUploadUsage(ctx, userID)
}

// ReadRecoveryFile is the checked, context-bound metadata read for startup recovery.
func ReadRecoveryFile(ctx context.Context, id string) (models.File, bool, error) {
	if ctx == nil {
		return models.File{}, false, uploadquota.ErrInvalid
	}
	if db == nil {
		return models.File{}, false, uploadquota.ErrSchema
	}
	return db.ReadRecoveryFile(ctx, id)
}

// ReadCleanupIDs is complete and bounded; an incomplete scan is an error.
func ReadCleanupIDs(ctx context.Context) ([]string, error) {
	if ctx == nil {
		return nil, uploadquota.ErrInvalid
	}
	if db == nil {
		return nil, uploadquota.ErrSchema
	}
	return db.ReadCleanupIDs(ctx)
}

// HasBlobReference includes other owners, expired shares and pending deletion.
func HasBlobReference(ctx context.Context, file models.File) (bool, error) {
	if ctx == nil {
		return false, uploadquota.ErrInvalid
	}
	if db == nil {
		return false, uploadquota.ErrSchema
	}
	return db.HasBlobReference(ctx, file)
}

// RetireCleanupFile conditionally removes the inspected row and its owned
// hotlink. sourceGone is internal checked storage evidence, never user input.
func RetireCleanupFile(ctx context.Context, file models.File, now int64, sourceGone bool) (bool, error) {
	if ctx == nil {
		return false, uploadquota.ErrInvalid
	}
	if db == nil {
		return false, uploadquota.ErrSchema
	}
	return db.RetireCleanupFile(ctx, file, now, sourceGone)
}

// ReadBlobCandidates is a complete bounded read of replacement retry anchors.
func ReadBlobCandidates(ctx context.Context) ([]blobreclaim.Candidate, error) {
	if ctx == nil {
		return nil, uploadquota.ErrInvalid
	}
	if db == nil {
		return nil, uploadquota.ErrSchema
	}
	return db.ReadBlobCandidates(ctx)
}

func ReadBlobCandidate(ctx context.Context, key string) (blobreclaim.Candidate, bool, error) {
	if ctx == nil {
		return blobreclaim.Candidate{}, false, uploadquota.ErrInvalid
	}
	if db == nil {
		return blobreclaim.Candidate{}, false, uploadquota.ErrSchema
	}
	return db.ReadBlobCandidate(ctx, key)
}

// HasAnyBlobReference includes every file ID, even a former replacement target
// which has since been changed back to this locator. The caller holds its blob
// publication lock through this scan, physical I/O and conditional retirement.
func HasAnyBlobReference(ctx context.Context, candidate blobreclaim.Candidate) (bool, error) {
	if ctx == nil {
		return false, uploadquota.ErrInvalid
	}
	if db == nil {
		return false, uploadquota.ErrSchema
	}
	return db.HasAnyBlobReference(ctx, candidate)
}

func RetireBlobCandidate(ctx context.Context, candidate blobreclaim.Candidate) (bool, error) {
	if ctx == nil {
		return false, uploadquota.ErrInvalid
	}
	if db == nil {
		return false, uploadquota.ErrSchema
	}
	return db.RetireBlobCandidate(ctx, candidate)
}

// ApplyFileState conditionally patches only server-owned file state fields.
func ApplyFileState(ctx context.Context, patch models.FileStatePatch) (models.File, bool, error) {
	if ctx == nil {
		return models.File{}, false, uploadquota.ErrInvalid
	}
	if db == nil {
		return models.File{}, false, uploadquota.ErrSchema
	}
	return db.ApplyFileState(ctx, patch)
}

// ReadBlobEncryption reads only bounded encryption metadata for one storage
// locator. It does not load names, passwords or all file metadata into memory.
func ReadBlobEncryption(ctx context.Context, hash, bucket string) (models.EncryptionInfo, bool, error) {
	if ctx == nil || len(hash) == 0 || len(hash) > uploadquota.MaxIDLength || len(bucket) > 1024 {
		return models.EncryptionInfo{}, false, uploadquota.ErrInvalid
	}
	return db.ReadBlobEncryption(ctx, hash, bucket)
}

// RunGarbageCollection runs the databases GC
func RunGarbageCollection() {
	db.RunGarbageCollection()
}

var osExit = os.Exit

// Upgrade migrates the DB to a new SupaShare version, if required
func Upgrade() {
	dbVersion := db.GetDbVersion()
	expectedVersion := db.GetSchemaVersion()
	if dbVersion > expectedVersion {
		fmt.Println("Error: Database is from a newer SupaShare version. Unable to continue.")
		osExit(1)
		return
	}
	if dbVersion < expectedVersion {
		db.Upgrade(dbVersion)
		db.SetDbVersion(expectedVersion)
		fmt.Printf("Successfully upgraded database to version %d\n", expectedVersion)
	}
}

// Close the database connection
func Close() {
	db.Close()
}

// Api Key Section

// GetAllApiKeys returns a map with all API keys
func GetAllApiKeys() map[string]models.ApiKey {
	return db.GetAllApiKeys()
}

// GetApiKey returns a models.ApiKey if valid or false if the ID is not valid
func GetApiKey(id string) (models.ApiKey, bool) {
	return db.GetApiKey(id)
}

// GetApiKeyByPublicKey returns an API key by using the public key
func GetApiKeyByPublicKey(publicKey string) (string, bool) {
	return db.GetApiKeyByPublicKey(publicKey)
}

// SaveApiKey saves the API key to the database
func SaveApiKey(apikey models.ApiKey) {
	db.SaveApiKey(apikey)
}

// InsertApiKey returns false on a credential collision and never overwrites it.
func InsertApiKey(apikey models.ApiKey) (bool, error) {
	return db.InsertApiKey(apikey)
}

// UpdateTimeApiKey writes the content of LastUsage to the database
func UpdateTimeApiKey(apikey models.ApiKey) {
	// To reduce database writes, the entry is only updated if the last timestamp is more than 30 seconds old
	if dbcache.RequireSaveApiKeyUsage(apikey.Id) {
		db.UpdateTimeApiKey(apikey)
	}
}

// DeleteApiKey deletes an API key with the given ID
func DeleteApiKey(id string) {
	db.DeleteApiKey(id)
}

// E2E Section

// SaveEnd2EndInfo stores the encrypted e2e info
func SaveEnd2EndInfo(info models.E2EInfoEncrypted, userId int) {
	info.AvailableFiles = nil
	db.SaveEnd2EndInfo(info, userId)
}

// GetEnd2EndInfo retrieves the encrypted e2e info
func GetEnd2EndInfo(userId int) models.E2EInfoEncrypted {
	return db.GetEnd2EndInfo(userId)
}

// DeleteEnd2EndInfo resets the encrypted e2e info
func DeleteEnd2EndInfo(userId int) {
	db.DeleteEnd2EndInfo(userId)
}

// Hotlink Section

// GetHotlink returns the id of the file associated or false if not found
func GetHotlink(id string) (string, bool) {
	return db.GetHotlink(id)
}

// GetAllHotlinks returns an array with all hotlink ids
func GetAllHotlinks() []string {
	return db.GetAllHotlinks()
}

// SaveHotlink stores the hotlink associated with the file in the database
func SaveHotlink(file models.File) {
	db.SaveHotlink(file)
}

// DeleteHotlink deletes a hotlink with the given hotlink ID
func DeleteHotlink(id string) {
	db.DeleteHotlink(id)
}

// Metadata Section

// GetAllMetadata returns a map of all available files
func GetAllMetadata() map[string]models.File {
	return db.GetAllMetadata()
}

// GetMetaDataById returns a models.File from the ID passed or false if the id is not valid
func GetMetaDataById(id string) (models.File, bool) {
	return db.GetMetaDataById(id)
}

// SaveMetaData stores the metadata of a file to the disk
func SaveMetaData(file models.File) {
	db.SaveMetaData(file)
}

// DeleteMetaData deletes information about a file
func DeleteMetaData(id string) {
	db.DeleteMetaData(id)
}

// IncreaseDownloadCount increases the download count of a file atomically
func IncreaseDownloadCount(id string, decreaseRemainingDownloads bool) {
	db.IncreaseDownloadCount(id, decreaseRemainingDownloads)
}

// GetDownloadsRemaining returns the remaining downloads of a file that does not implement UnlimitedDownloads
func GetDownloadsRemaining(id string) int {
	return db.GetDownloadsRemaining(id)
}

// Session Section

// Session mutations are coordinated within this process. Reads may precede a
// revocation; renewal must therefore compare the stored record under this lock.
// This is not a coordination protocol for multiple SupaShare processes.
var sessionMutation sync.Mutex

// GetSession returns the session with the given ID or false if not a valid ID
func GetSession(id string) (models.Session, bool) {
	session, ok := db.GetSession(id)
	return session, ok && session.Successor == ""
}

// SaveSession stores the given session. After the expiry passed, it will be deleted automatically
func SaveSession(id string, session models.Session) {
	sessionMutation.Lock()
	defer sessionMutation.Unlock()
	db.SaveSession(id, session)
}

// RotateSession replaces an unchanged, live session at most once. Revocation
// and rotation share the same critical section for both supported providers.
func RotateSession(id, replacementID string, expected, replacement models.Session) bool {
	sessionMutation.Lock()
	defer sessionMutation.Unlock()
	current, ok := db.GetSession(id)
	if !ok || current.Successor != "" || replacement.Successor != "" || current != expected || current.ValidUntil < time.Now().Unix() ||
		replacement.ValidUntil < current.ValidUntil ||
		replacementID == "" || replacementID == id || replacement.UserId != current.UserId {
		return false
	}
	if _, exists := db.GetSession(replacementID); exists {
		return false
	}
	// Revoke the old credential before saving its successor. Keep an alias until
	// its original cookie expires, so a browser still holding it can log out
	// the replacement. Aliases never authenticate and survive process restarts.
	user, exists := db.GetUser(current.UserId)
	if !exists || user.AuthGeneration != current.AuthGeneration || replacement.AuthGeneration != current.AuthGeneration {
		return false
	}
	current.Successor = replacementID
	db.SaveSession(id, current)
	saved, err := db.SaveSessionIfCredentials(replacementID, replacement, user)
	return err == nil && saved
}

// DeleteSession revokes a session and all of its rotated successors.
func DeleteSession(id string) {
	sessionMutation.Lock()
	defer sessionMutation.Unlock()
	// Read through the provider, not GetSession, which hides aliases. Keep the
	// predecessor until its descendants are gone: a failed delete must not orphan
	// a live successor. Rotation holds this same lock and cannot extend the chain.
	var lineage []string
	seen := make(map[string]bool)
	for id != "" && !seen[id] {
		seen[id] = true
		session, ok := db.GetSession(id)
		if !ok {
			break
		}
		lineage = append(lineage, id)
		id = session.Successor
	}
	for i := len(lineage) - 1; i >= 0; i-- {
		db.DeleteSession(lineage[i])
	}
}

// DeleteAllSessions logs all users out
func DeleteAllSessions() {
	sessionMutation.Lock()
	defer sessionMutation.Unlock()
	db.DeleteAllSessions()
}

// DeleteAllSessionsByUser logs the specific users out
func DeleteAllSessionsByUser(userId int) {
	sessionMutation.Lock()
	defer sessionMutation.Unlock()
	db.DeleteAllSessionsByUser(userId)
}

// User Section

// GetAllUsers returns a map with all users
func GetAllUsers() []models.User {
	return db.GetAllUsers()
}

// GetUser returns a models.User if valid or false if the ID is not valid
func GetUser(id int) (models.User, bool) {
	return db.GetUser(id)
}

// GetUserByName returns a models.User if valid or false if the email is not valid
func GetUserByName(username string) (models.User, bool) {
	username = strings.ToLower(username)
	return db.GetUserByName(username)
}

// SaveUser saves a user to the database. If isNewUser is true, a new Id will be generated
func SaveUser(user models.User, isNewUser bool) {
	if user.Name == "" {
		panic("username cannot be empty")
	}
	user.Name = strings.ToLower(user.Name)
	db.SaveUser(user, isNewUser)
}

// UpdateUserResetCredentials changes only credentials if the target's authorization
// and credential snapshot still matches. A false result is a stale/missing target,
// not a successful reset. It does not coordinate in-flight login/session issuance.
func UpdateUserResetCredentials(expected models.User, password string, reset bool) (bool, error) {
	return db.UpdateUserResetCredentials(expected, password, reset)
}

// UpdateUserLastOnline writes the last online time to the database
func UpdateUserLastOnline(id int) {
	// To reduce database writes, the entry is only updated if the last timestamp is more than 30 seconds old
	if dbcache.RequireSaveUserOnline(id) {
		db.UpdateUserLastOnline(id)
	}
}

// DeleteUser deletes a user with the given ID
func DeleteUser(id int) {
	db.DeleteUser(id)
	// A deleted account must never pass its verified address to a later
	// account that might reuse the ID. Hourly cleanup retries on failure.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.ApplyNotificationState(ctx, func(s *notifystate.State) (bool, error) {
		return notifystate.DeleteUser(s, id), nil
	}); err != nil && !errors.Is(err, uploadquota.ErrNotFound) {
		fmt.Println("Notification binding of the deleted user could not be removed; it will be retried")
	}
}

// GetSuperAdmin returns the models.User data for the super admin
func GetSuperAdmin() (models.User, bool) {
	users := db.GetAllUsers()
	for _, user := range users {
		if user.IsSuperAdmin() {
			return user, true
		}
	}
	return models.User{}, false
}

// EditSuperAdmin changes parameters of the super admin. If no user exists, a new superadmin will be created
// Returns an error if at least one user exists, but no superadmin
func EditSuperAdmin(username, passwordHash string) error {
	user, ok := GetSuperAdmin()
	if !ok {
		if len(GetAllUsers()) != 0 {
			return errors.New("at least one user exists, but no superadmin found")
		}
		newAdmin := models.User{
			Name:        username,
			Permissions: models.UserPermissionAll,
			UserLevel:   models.UserLevelSuperAdmin,
			Password:    passwordHash,
		}
		db.SaveUser(newAdmin, true)
		return nil
	}
	if passwordHash != "" {
		changed, err := db.UpdateUserResetCredentials(user, passwordHash, user.ResetPassword)
		if err != nil {
			return err
		}
		if !changed {
			return errors.New("superadmin credentials changed concurrently; retry setup")
		}
		user.Password = passwordHash
		user.AuthGeneration++
	}
	if username != "" {
		updated := user
		updated.Name = username
		changed, err := db.UpdateUserProfile(user, updated)
		if err != nil {
			return err
		}
		if !changed {
			return errors.New("superadmin profile changed concurrently; retry setup")
		}
	}

	return nil
}

// File Requests

// GetFileRequest returns the FileRequest or false if not found
func GetFileRequest(id string) (models.FileRequest, bool) {
	return db.GetFileRequest(id)
}

// GetAllFileRequests returns an array with all file requests, ordered by creation date
func GetAllFileRequests() []models.FileRequest {
	return db.GetAllFileRequests()
}

// SaveFileRequest stores the file request associated with the file in the database
func SaveFileRequest(request models.FileRequest) {
	db.SaveFileRequest(request)
}

// DeleteFileRequest deletes a file request with the given ID
func DeleteFileRequest(request models.FileRequest) {
	db.DeleteFileRequest(request)
}

// Statistics

// GetStatTraffic returns the total traffic from statistics
func GetStatTraffic() uint64 {
	return db.GetStatTraffic()
}

// SaveStatTraffic stores the total traffic
func SaveStatTraffic(totalTraffic uint64) {
	db.SaveStatTraffic(totalTraffic)
}

// SaveTrafficSince stores the beginning of traffic counting
func SaveTrafficSince(since int64) {
	db.SaveTrafficSince(since)
}

// GetTrafficSince gets the beginning of traffic counting
func GetTrafficSince() (int64, bool) {
	return db.GetTrafficSince()
}

// CreateUserApiKey creates a bounded ordinary key without replacing credentials.
func CreateUserApiKey(key models.ApiKey) (bool, error) {
	return db.CreateUserApiKey(key)
}

// Field-scoped updates preserve unrelated concurrent changes and never upsert.
func UpdateApiKeyName(id, name string) (bool, error) { return db.UpdateApiKeyName(id, name) }
func UpdateApiKeyPermission(id string, permission models.ApiPermission, grant bool) (bool, error) {
	return db.UpdateApiKeyPermission(id, permission, grant)
}

// SaveSessionIfCredentials binds issuance to the exact credential snapshot verified
// before password hashing. The provider performs comparison and insertion atomically.
func SaveSessionIfCredentials(id string, session models.Session, expected models.User) (bool, error) {
	return db.SaveSessionIfCredentials(id, session, expected)
}
func RehashPassword(expected models.User, password string) (bool, error) {
	return db.RehashPassword(expected, password)
}

func UpdateUserProfile(expected models.User, updated models.User) (bool, error) {
	return db.UpdateUserProfile(expected, updated)
}

func CreateTemporaryApiKey(key models.ApiKey) (bool, error) {
	return db.CreateTemporaryApiKey(key)
}

// ClaimHotlink never replaces an existing capability mapping.
func ClaimHotlink(file models.File) error { return db.ClaimHotlink(file) }

// CreateFileMetadata atomically creates a new file and optional hotlink.
func CreateFileMetadata(file models.File) error { return db.CreateFileMetadata(file) }
