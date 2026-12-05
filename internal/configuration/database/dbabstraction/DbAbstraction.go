package dbabstraction

import (
	"context"
	"fmt"

	"github.com/Activer007/SupaShare/internal/blobreclaim"
	"github.com/Activer007/SupaShare/internal/configuration/database/provider/redis"
	"github.com/Activer007/SupaShare/internal/configuration/database/provider/sqlite"
	"github.com/Activer007/SupaShare/internal/models"
	"github.com/Activer007/SupaShare/internal/notification/notifystate"
	"github.com/Activer007/SupaShare/internal/uploadquota"
)

const (
	// TypeSqlite specifies to use an SQLite database
	TypeSqlite = iota
	// TypeRedis specifies to use a Redis database
	TypeRedis
)

// Database declares the required functions for a database connection
type Database interface {
	CreateOIDCUser(string, string, string, models.UserPermission) (models.User, error)
	GetOIDCUser(string, string) (models.User, bool, error)
	BindOIDCIdentity(string, string, int) error
	ListOIDCIdentities() ([]models.OIDCIdentity, error)
	InsertDelivery(context.Context, models.Delivery) (bool, error)
	CreateDeliveryLimited(context.Context, models.Delivery, int64) (bool, error)
	ListDeliveriesPage(context.Context, int, string, int) ([]models.Delivery, error)
	PruneDeliveries(context.Context, int64, int) (int, error)
	ReadDelivery(context.Context, string) (models.Delivery, bool, error)
	ListDeliveries(context.Context, int) ([]models.Delivery, error)
	ReadAllDeliveries(context.Context) ([]models.Delivery, error)
	RevokeDelivery(context.Context, string, int, int64) (bool, error)
	// Quota operations are internal transaction primitives. HTTP integration
	// must authenticate the caller and confirm cleanup before releasing staging.
	ApplyUploadQuota(context.Context, uploadquota.Change) (uploadquota.Reservation, error)
	ReadUploadQuota(context.Context) (uploadquota.Ledger, error)
	// ReadUserUploadUsage returns logical metadata usage from one checked, read-only snapshot.
	ReadUserUploadUsage(context.Context, int) (uploadquota.Usage, error)
	ReadBlobEncryption(context.Context, string, string) (models.EncryptionInfo, bool, error)
	ReadRecoveryFile(context.Context, string) (models.File, bool, error)
	ReadCleanupIDs(context.Context) ([]string, error)
	HasBlobReference(context.Context, models.File) (bool, error)
	RetireCleanupFile(context.Context, models.File, int64, bool) (bool, error)
	ReadBlobCandidates(context.Context) ([]blobreclaim.Candidate, error)
	ReadBlobCandidate(context.Context, string) (blobreclaim.Candidate, bool, error)
	HasAnyBlobReference(context.Context, blobreclaim.Candidate) (bool, error)
	RetireBlobCandidate(context.Context, blobreclaim.Candidate) (bool, error)
	ImportBlobCandidates(context.Context, []blobreclaim.Candidate) error
	ApplyFileState(context.Context, models.FileStatePatch) (models.File, bool, error)
	ImportUploadQuota(context.Context, uploadquota.Ledger) error
	// Notification state is one bounded document. Apply runs a side-effect free
	// mutation atomically; it may be retried by optimistic backends.
	ReadNotificationState(context.Context) (notifystate.State, error)
	ApplyNotificationState(context.Context, func(*notifystate.State) (bool, error)) error
	ImportNotificationState(context.Context, notifystate.State) error
	CheckEmptyForMigration(context.Context) error
	// GetType returns identifier of the underlying interface
	GetType() int

	// Upgrade migrates the DB to a new SupaShare version, if required
	Upgrade(currentDbVersion int)
	// RunGarbageCollection runs the databases GC
	RunGarbageCollection()
	// Close the database connection
	Close()

	// GetDbVersion gets the version number of the database
	GetDbVersion() int
	// SetDbVersion sets the version number of the database
	SetDbVersion(newVersion int)
	// GetSchemaVersion returns the version number, that the database should be if fully upgraded
	GetSchemaVersion() int

	// GetAllApiKeys returns a map with all API keys
	GetAllApiKeys() map[string]models.ApiKey
	// GetApiKey returns a models.ApiKey if valid or false if the ID is not valid
	GetApiKey(id string) (models.ApiKey, bool)
	// SaveApiKey saves the API key to the database
	SaveApiKey(apikey models.ApiKey)
	// InsertApiKey atomically creates a key without replacing an existing credential.
	InsertApiKey(apikey models.ApiKey) (bool, error)
	// CreateUserApiKey atomically enforces ordinary-key quotas before insertion.
	CreateUserApiKey(apikey models.ApiKey) (bool, error)
	// CreateTemporaryApiKey atomically bounds outstanding system credentials.
	CreateTemporaryApiKey(apikey models.ApiKey) (bool, error)
	// Field updates are atomic and never create/revive a removed credential.
	UpdateApiKeyName(id, name string) (bool, error)
	UpdateApiKeyPermission(id string, permission models.ApiPermission, grant bool) (bool, error)
	// UpdateTimeApiKey writes the content of LastUsage to the database
	UpdateTimeApiKey(apikey models.ApiKey)
	// DeleteApiKey deletes an API key with the given ID
	DeleteApiKey(id string)
	// GetApiKeyByPublicKey returns an API key by using the public key
	GetApiKeyByPublicKey(publicKey string) (string, bool)

	// SaveEnd2EndInfo stores the encrypted e2e info
	SaveEnd2EndInfo(info models.E2EInfoEncrypted, userId int)
	// GetEnd2EndInfo retrieves the encrypted e2e info
	GetEnd2EndInfo(userId int) models.E2EInfoEncrypted
	// DeleteEnd2EndInfo resets the encrypted e2e info
	DeleteEnd2EndInfo(userId int)

	// GetHotlink returns the id of the file associated or false if not found
	GetHotlink(id string) (string, bool)
	// GetAllHotlinks returns an array with all hotlink ids
	GetAllHotlinks() []string
	// SaveHotlink stores the hotlink associated with the file in the database
	SaveHotlink(file models.File)
	ClaimHotlink(file models.File) error
	CreateFileMetadata(file models.File) error
	// DeleteHotlink deletes a hotlink with the given hotlink ID
	DeleteHotlink(id string)

	// GetAllMetadata returns a map of all available files
	GetAllMetadata() map[string]models.File
	// GetMetaDataById returns a models.File from the ID passed or false if the id is not valid
	GetMetaDataById(id string) (models.File, bool)
	// SaveMetaData stores the metadata of a file to the disk
	SaveMetaData(file models.File)
	// DeleteMetaData deletes information about a file
	DeleteMetaData(id string)
	// IncreaseDownloadCount increases the download count of a file, preventing race conditions
	IncreaseDownloadCount(id string, decreaseRemainingDownloads bool)
	// GetDownloadsRemaining returns the remaining downloads of a file that does not implement UnlimitedDownloads
	GetDownloadsRemaining(id string) int

	// GetSession returns the session with the given ID or false if not a valid ID
	GetSession(id string) (models.Session, bool)
	// SaveSession stores the given session. After the expiry passed, it will be deleted automatically
	SaveSession(id string, session models.Session)
	// DeleteSession deletes a session with the given ID
	DeleteSession(id string)
	// DeleteAllSessions logs all users out
	DeleteAllSessions()
	// DeleteAllSessionsByUser logs the specific users out
	DeleteAllSessionsByUser(userId int)

	// GetAllUsers returns a map with all users
	GetAllUsers() []models.User
	// GetUser returns a models.User if valid or false if the ID is not valid
	GetUser(id int) (models.User, bool)
	// GetUserByName returns a models.User if valid or false if the username is not valid
	GetUserByName(email string) (models.User, bool)
	// SaveUser saves a user to the database. If isNewUser is true, a new Id will be generated
	SaveUser(user models.User, isNewUser bool)
	SaveSessionIfCredentials(id string, session models.Session, expected models.User) (bool, error)
	RehashPassword(expected models.User, password string) (bool, error)
	UpdateUserProfile(expected models.User, updated models.User) (bool, error)
	// UpdateUserResetCredentials conditionally updates only credential-reset fields.
	UpdateUserResetCredentials(expected models.User, password string, reset bool) (bool, error)
	// UpdateUserLastOnline writes the last online time to the database
	UpdateUserLastOnline(id int)
	// DeleteUser deletes a user with the given ID
	DeleteUser(id int)

	// GetFileRequest returns the FileRequest or false if not found
	GetFileRequest(id string) (models.FileRequest, bool)
	CreateFileRequestLimited(context.Context, models.FileRequest, models.ApiKey) (bool, error)
	UpdateFileRequest(context.Context, models.FileRequest, models.FileRequest) (bool, error)
	ListFileRequestsPage(context.Context, int, string, int) ([]models.FileRequest, error)
	ReadFileRequestFiles(context.Context, string) (map[string]models.File, error)
	PruneFileRequests(context.Context, int64, int) (int, error)

	// GetAllFileRequests returns an array with all file requests, ordered by creation date
	GetAllFileRequests() []models.FileRequest
	// SaveFileRequest stores the file request associated with the file in the database
	SaveFileRequest(request models.FileRequest)
	// DeleteFileRequest deletes a file request with the given ID
	DeleteFileRequest(request models.FileRequest)

	// GetStatTraffic returns the total traffic from statistics
	GetStatTraffic() uint64
	// SaveStatTraffic stores the total traffic
	SaveStatTraffic(totalTraffic uint64)
	// SaveTrafficSince stores the beginning of traffic counting
	SaveTrafficSince(since int64)
	// GetTrafficSince gets the beginning of traffic counting
	GetTrafficSince() (int64, bool)
}

// GetNew connects to the given database and initialises it
func GetNew(config models.DbConnection) (Database, error) {
	switch config.Type {
	case TypeSqlite:
		return sqlite.New(config)
	case TypeRedis:
		return redis.New(config)
	default:
		return nil, fmt.Errorf("unsupported database: type %v", config.Type)
	}
}
