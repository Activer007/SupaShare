package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Activer007/SupaShare/internal/helper"
	"github.com/Activer007/SupaShare/internal/models"
	"github.com/Activer007/SupaShare/internal/storage"
	"github.com/Activer007/SupaShare/internal/storage/chunking"
	"github.com/Activer007/SupaShare/internal/storage/delivery"
)

type apiRoute struct {
	Url              string               // The API endpoint
	HasWildcard      bool                 // True if the endpoint contains the ID as a sub-URL
	IsFileRequestApi bool                 // True if the endpoint is used for public uploads
	AdminOnly        bool                 // True if the endpoint requires admin/superadmin permissions
	NoJsonResponse   bool                 // True if the endpoint does not always return a JSON response
	UIOnly           bool                 // True if only browser-session keys may call it (not published, no user API keys)
	LongTransfer     bool                 // Preserve file-transfer I/O budgets (including chunk assembly)
	ApiPerm          models.ApiPermission // Required permission to access the endpoint
	RequestParser    requestParser        // Parser for the supplied parameters
	execution        apiFunc              // Execution function for the endpoint
}

func (r apiRoute) Continue(w http.ResponseWriter, request requestParser, user models.User, apiKey models.ApiKey) {
	r.execution(w, request, user, apiKey)
}

type apiFunc func(w http.ResponseWriter, request requestParser, user models.User, apiKey models.ApiKey)

var routes = []apiRoute{
	{Url: "/quota/summary", ApiPerm: models.ApiPermView, execution: apiQuotaSummary, RequestParser: &paramQuotaSummary{}},
	{Url: "/deliveries/create", ApiPerm: models.ApiPermUpload, execution: apiDeliveryCreate, RequestParser: &paramDeliveryCreate{}},
	{Url: "/deliveries/list", ApiPerm: models.ApiPermView, execution: apiDeliveryList, RequestParser: &paramDeliveryList{}},
	{Url: "/deliveries/revoke", ApiPerm: models.ApiPermDelete, execution: apiDeliveryRevoke, RequestParser: &paramDeliveryRevoke{}},
	{
		Url:           "/info/version",
		ApiPerm:       models.ApiPermNone,
		execution:     apiVersionInfo,
		RequestParser: nil,
	},
	{
		Url:           "/info/config",
		ApiPerm:       models.ApiPermUpload,
		execution:     apiConfigInfo,
		RequestParser: nil,
	},
	{
		Url:            "/files/download/",
		LongTransfer:   true,
		ApiPerm:        models.ApiPermDownload,
		execution:      apiDownloadSingle,
		NoJsonResponse: true,
		HasWildcard:    true,
		RequestParser:  &paramFilesDownloadSingle{},
	},
	{
		Url:            "/files/downloadzip",
		LongTransfer:   true,
		ApiPerm:        models.ApiPermDownload,
		NoJsonResponse: true,
		execution:      apiDownloadZip,
		RequestParser:  &paramFilesDownloadZip{},
	},
	{
		Url:           "/files/changeOwner",
		ApiPerm:       models.ApiPermEdit,
		AdminOnly:     true,
		execution:     apiChangeFileOwner,
		RequestParser: &paramFilesChangeOwner{},
	},
	{
		Url:           "/files/list",
		ApiPerm:       models.ApiPermView,
		execution:     apiList,
		RequestParser: &paramFilesListAll{},
	},
	{
		Url:           "/files/list/",
		ApiPerm:       models.ApiPermView,
		execution:     apiListSingle,
		HasWildcard:   true,
		RequestParser: &paramFilesListSingle{},
	},
	{
		Url:           "/chunk/add",
		LongTransfer:  true,
		ApiPerm:       models.ApiPermUpload,
		execution:     apiChunkAdd,
		RequestParser: &paramChunkAdd{},
	},
	{
		Url:           "/chunk/complete",
		LongTransfer:  true,
		ApiPerm:       models.ApiPermUpload,
		execution:     apiChunkComplete,
		RequestParser: &paramChunkComplete{},
	},
	{
		Url:           "/files/add",
		LongTransfer:  true,
		ApiPerm:       models.ApiPermUpload,
		execution:     apiUploadFile,
		RequestParser: &paramFilesAdd{},
	},
	{
		Url:           "/files/delete",
		ApiPerm:       models.ApiPermDelete,
		execution:     apiDeleteFile,
		RequestParser: &paramFilesDelete{},
	},
	{
		Url:           "/files/duplicate",
		ApiPerm:       models.ApiPermUpload,
		execution:     apiDuplicateFile,
		RequestParser: &paramFilesDuplicate{},
	},
	{
		Url:           "/files/modify",
		ApiPerm:       models.ApiPermEdit,
		execution:     apiEditFile,
		RequestParser: &paramFilesModify{},
	},
	{
		Url:           "/files/replace",
		ApiPerm:       models.ApiPermReplace,
		execution:     apiReplaceFile,
		RequestParser: &paramFilesReplace{},
	},
	{
		Url:           "/files/restore",
		ApiPerm:       models.ApiPermDelete,
		execution:     apiRestoreFile,
		RequestParser: &paramFilesRestore{},
	},
	{
		Url:           "/auth/create",
		ApiPerm:       models.ApiPermApiMod,
		execution:     apiCreateApiKey,
		RequestParser: &paramAuthCreate{},
	},
	{
		Url:           "/auth/friendlyname",
		ApiPerm:       models.ApiPermApiMod,
		execution:     apiChangeFriendlyName,
		RequestParser: &paramAuthFriendlyName{},
	},
	{
		Url:           "/auth/modify",
		ApiPerm:       models.ApiPermApiMod,
		execution:     apiModifyApiKey,
		RequestParser: &paramAuthModify{},
	},
	{
		Url:           "/auth/delete",
		ApiPerm:       models.ApiPermApiMod,
		execution:     apiDeleteKey,
		RequestParser: &paramAuthDelete{},
	},
	{
		Url:           "/user/create",
		ApiPerm:       models.ApiPermManageUsers,
		execution:     apiCreateUser,
		RequestParser: &paramUserCreate{},
	},
	{
		Url:           "/user/changeRank",
		ApiPerm:       models.ApiPermManageUsers,
		execution:     apiChangeUserRank,
		RequestParser: &paramUserChangeRank{},
	},
	{
		Url:           "/user/delete",
		ApiPerm:       models.ApiPermManageUsers,
		execution:     apiDeleteUser,
		RequestParser: &paramUserDelete{},
	},
	{
		Url:           "/user/modify",
		ApiPerm:       models.ApiPermManageUsers,
		execution:     apiModifyUser,
		RequestParser: &paramUserModify{},
	},
	{
		Url:           "/user/resetPassword",
		ApiPerm:       models.ApiPermManageUsers,
		execution:     apiResetPassword,
		RequestParser: &paramUserResetPw{},
	},
	{
		Url:           "/uploadrequest/list",
		ApiPerm:       models.ApiPermManageFileRequests,
		execution:     apiUploadRequestList,
		RequestParser: &paramURequestPage{},
	},
	{
		Url:           "/uploadrequest/list/",
		ApiPerm:       models.ApiPermManageFileRequests,
		execution:     apiUploadRequestListSingle,
		HasWildcard:   true,
		RequestParser: &paramURequestListSingle{},
	},
	{
		Url:           "/uploadrequest/save",
		ApiPerm:       models.ApiPermManageFileRequests,
		execution:     apiURequestSave,
		RequestParser: &paramURequestSave{},
	},
	{
		Url:           "/uploadrequest/delete",
		ApiPerm:       models.ApiPermManageFileRequests,
		execution:     apiURequestDelete,
		RequestParser: &paramURequestDelete{},
	},
	{
		Url:              "/uploadrequest/chunk/add",
		LongTransfer:     true,
		ApiPerm:          models.ApiPermNone,
		execution:        apiChunkUploadRequestAdd,
		IsFileRequestApi: true,
		RequestParser:    &paramChunkUploadRequestAdd{},
	},
	{
		Url:              "/uploadrequest/chunk/complete",
		LongTransfer:     true,
		ApiPerm:          models.ApiPermNone,
		IsFileRequestApi: true,
		execution:        apiChunkUploadRequestComplete,
		RequestParser:    &paramChunkUploadRequestComplete{},
	},
	{
		Url:              "/uploadrequest/chunk/reserve",
		ApiPerm:          models.ApiPermNone,
		IsFileRequestApi: true,
		execution:        apiChunkReserve,
		RequestParser:    &paramChunkReserve{},
	},
	{
		Url:              "/uploadrequest/chunk/unreserve",
		ApiPerm:          models.ApiPermNone,
		IsFileRequestApi: true,
		execution:        apiChunkUnreserve,
		RequestParser:    &paramChunkUnreserve{},
	},
	{
		Url:           "/logs/delete",
		ApiPerm:       models.ApiPermManageLogs,
		AdminOnly:     true,
		execution:     apiLogsDelete,
		RequestParser: &paramLogsDelete{},
	},
	{
		Url:           "/logs/systemStatus",
		ApiPerm:       models.ApiPermManageLogs,
		execution:     apiLogSystemStatus,
		RequestParser: nil,
	},
	{
		Url:           "/logs/resetTraffic",
		ApiPerm:       models.ApiPermManageLogs,
		AdminOnly:     true,
		execution:     apiLogResetTraffic,
		RequestParser: nil,
	},
	{
		Url:           "/logs/get",
		ApiPerm:       models.ApiPermManageLogs,
		execution:     apiLogsGet,
		RequestParser: &paramLogsGet{},
	},
	{
		Url:           "/e2e/get", // not published in API documentation
		ApiPerm:       models.ApiPermUpload,
		execution:     apiE2eGet,
		RequestParser: &paramE2eLease{},
	},
	{
		Url:           "/e2e/set", // not published in API documentation
		ApiPerm:       models.ApiPermUpload,
		execution:     apiE2eSet,
		RequestParser: &paramE2eStore{},
	},
	{
		Url:           "/e2e/mutex/lock", // not published in API documentation
		ApiPerm:       models.ApiPermUpload,
		execution:     apiE2eMutexLock,
		RequestParser: &paramE2eAcquire{},
	},
	{
		Url:           "/e2e/mutex/unlock", // not published in API documentation
		ApiPerm:       models.ApiPermUpload,
		execution:     apiE2eMutexUnlock,
		RequestParser: &paramE2eLease{},
	},
	// Email notification settings are managed only through the Web UI.
	{Url: "/notifications/me", UIOnly: true, ApiPerm: models.ApiPermView, execution: apiNotifyMe, RequestParser: &paramNotifyPlain{}},
	{Url: "/notifications/email/request", UIOnly: true, ApiPerm: models.ApiPermView, execution: apiNotifyEmailRequest, RequestParser: &paramNotifyEmailRequest{}},
	{Url: "/notifications/email/verify", UIOnly: true, ApiPerm: models.ApiPermView, execution: apiNotifyEmailVerify, RequestParser: &paramNotifyEmailVerify{}},
	{Url: "/notifications/email/cancel", UIOnly: true, ApiPerm: models.ApiPermView, execution: apiNotifyEmailCancel, RequestParser: &paramNotifyPlain{}},
	{Url: "/notifications/email/language", UIOnly: true, ApiPerm: models.ApiPermView, execution: apiNotifyEmailLanguage, RequestParser: &paramNotifyEmailLanguage{}},
	{Url: "/notifications/email/delete", UIOnly: true, ApiPerm: models.ApiPermView, execution: apiNotifyEmailDelete, RequestParser: &paramNotifyPlain{}},
	{Url: "/notifications/subscription", UIOnly: true, ApiPerm: models.ApiPermView, execution: apiNotifySubscription, RequestParser: &paramNotifySubscription{}},
	{Url: "/notifications/requests/status", UIOnly: true, ApiPerm: models.ApiPermView, execution: apiNotifyRequestStatus, RequestParser: &paramNotifyRequestStatus{}},
	{Url: "/notifications/admin/status", UIOnly: true, AdminOnly: true, ApiPerm: models.ApiPermView, execution: apiNotifyAdminStatus, RequestParser: &paramNotifyPlain{}},
	{Url: "/notifications/admin/settings", UIOnly: true, AdminOnly: true, ApiPerm: models.ApiPermView, execution: apiNotifyAdminSettings, RequestParser: &paramNotifyAdminSettings{}},
	{Url: "/notifications/admin/test", UIOnly: true, AdminOnly: true, ApiPerm: models.ApiPermView, execution: apiNotifyAdminTest, RequestParser: &paramNotifyPlain{}},
}

func getRouting(requestUrl string) (apiRoute, bool) {
	for _, route := range routes {
		if (!route.HasWildcard && requestUrl == route.Url) ||
			(route.HasWildcard && strings.HasPrefix(requestUrl, route.Url)) {
			return route, true
		}
	}
	return apiRoute{}, false
}

// UsesTransferBudget uses the same matcher as Process. This is only a resource
// policy; API key, user, ownership and File Request authorization are unchanged.
func UsesTransferBudget(r *http.Request) bool {
	route, ok := getRouting(parseRequestUrl(r))
	return ok && route.LongTransfer
}

type requestParser interface {
	// ParseRequest reads the supplied headers, stores them and afterwards calls ProcessParameter()
	ParseRequest(r *http.Request) error
	// ProcessParameter goes through the submitted parameters, checks them and converts them to expected values
	ProcessParameter(r *http.Request) error
	// New returns an empty struct of the type
	New() requestParser
}

type paramDeliveryCreate struct {
	Request *http.Request
	Input   delivery.Input
}

type paramDeliveryList struct {
	Request *http.Request
	Before  string
	Limit   int
}

type paramQuotaSummary struct{ Request *http.Request }

type paramDeliveryRevoke struct {
	Request *http.Request
	Token   string
}

type paramFilesListAll struct {
	ShowFileRequests bool `header:"showFileRequests"`
	foundHeaders     map[string]bool
}

func (p *paramFilesListAll) ProcessParameter(_ *http.Request) error {
	return nil
}

type paramFilesListSingle struct {
	Id string
}

func (p *paramFilesListSingle) ProcessParameter(r *http.Request) error {
	url := parseRequestUrl(r)
	p.Id = strings.TrimPrefix(url, "/files/list/")
	return nil
}

type paramFilesDownloadSingle struct {
	Id              string
	WebRequest      *http.Request
	IncreaseCounter bool `header:"increaseCounter"`
	PresignUrl      bool `header:"presignUrl"`
	foundHeaders    map[string]bool
}

func (p *paramFilesDownloadSingle) ProcessParameter(r *http.Request) error {
	p.WebRequest = r
	url := parseRequestUrl(r)
	p.Id = strings.TrimPrefix(url, "/files/download/")
	return nil
}

type paramFilesDownloadZip struct {
	Ids             []string
	WebRequest      *http.Request
	FileIds         string `header:"ids" required:"true"`
	Filename        string `header:"filename" supportBase64:"true"`
	IncreaseCounter bool   `header:"increaseCounter"`
	PresignUrl      bool   `header:"presignUrl"`
	foundHeaders    map[string]bool
}

func (p *paramFilesDownloadZip) ProcessParameter(r *http.Request) error {
	ids := strings.Split(p.FileIds, ",")
	slices.Sort(ids)
	p.Ids = slices.Compact(ids)
	p.WebRequest = r
	return nil
}

type paramFilesAdd struct {
	Request *http.Request
}

func (p *paramFilesAdd) ProcessParameter(r *http.Request) error {
	p.Request = r
	return nil
}

type paramFilesChangeOwner struct {
	Request      *http.Request
	Id           string `header:"id" required:"true"`
	NewOwner     int    `header:"newOwner" required:"true"`
	foundHeaders map[string]bool
}

func (p *paramFilesChangeOwner) ProcessParameter(r *http.Request) error {
	p.Request = r
	return nil
}

type paramFilesDuplicate struct {
	Request            *http.Request
	Id                 string `header:"id" required:"true"`
	AsShare            bool   `header:"asShare"`
	AllowedDownloads   int    `header:"allowedDownloads"`
	ExpiryDays         int    `header:"expiryDays"`
	Password           string `header:"password"`
	KeepPassword       bool   `header:"originalPassword"`
	FileName           string `header:"filename"`
	UnlimitedDownloads bool
	UnlimitedTime      bool
	RequestedChanges   int
	foundHeaders       map[string]bool
}

func (p *paramFilesDuplicate) ProcessParameter(r *http.Request) error {
	p.Request = r
	if p.AsShare {
		for _, header := range []string{"allowedDownloads", "expiryDays", "password", "originalPassword", "filename"} {
			if p.foundHeaders[header] {
				return errors.New("asShare cannot be combined with changes to file rules")
			}
		}
	}
	if p.foundHeaders["allowedDownloads"] {
		p.RequestedChanges |= storage.ParamDownloads
		if p.AllowedDownloads == 0 {
			p.UnlimitedDownloads = true
		}
	}
	if p.foundHeaders["expiryDays"] {
		p.RequestedChanges |= storage.ParamExpiry
		if p.ExpiryDays == 0 {
			p.UnlimitedTime = true
		}
	}
	if !p.KeepPassword {
		if p.foundHeaders["password"] {
			p.RequestedChanges |= storage.ParamPassword
		}
	}
	if p.foundHeaders["filename"] {
		p.RequestedChanges |= storage.ParamName
		p.FileName = helper.SanitiseFilename(p.FileName)
	}
	return nil
}

type paramFilesModify struct {
	Id                 string `header:"id" required:"true"`
	AllowedDownloads   int    `header:"allowedDownloads"`
	ExpiryTimestamp    int64  `header:"expiryTimestamp"`
	Password           string `header:"password"`
	KeepPassword       bool   `header:"originalPassword"`
	UnlimitedDownloads bool
	UnlimitedExpiry    bool
	IsPasswordSet      bool
	foundHeaders       map[string]bool
}

func (p *paramFilesModify) ProcessParameter(_ *http.Request) error {
	if p.foundHeaders["allowedDownloads"] && p.AllowedDownloads == 0 {
		p.UnlimitedDownloads = true
	}
	if p.foundHeaders["expiryTimestamp"] && p.ExpiryTimestamp == 0 {
		p.UnlimitedExpiry = true
	}
	p.IsPasswordSet = p.foundHeaders["password"]
	return nil
}

type paramFilesReplace struct {
	Request       *http.Request
	Id            string `header:"id" required:"true"`
	IdNewContent  string `header:"idNewContent" required:"true"`
	DeleteNewFile bool   `header:"deleteNewFile"`
	foundHeaders  map[string]bool
}

func (p *paramFilesReplace) ProcessParameter(r *http.Request) error {
	p.Request = r
	return nil
}

type paramFilesDelete struct {
	Request      *http.Request
	Id           string `header:"id" required:"true"`
	DelaySeconds int    `header:"delay"`
	foundHeaders map[string]bool
}

func (p *paramFilesDelete) ProcessParameter(r *http.Request) error {
	p.Request = r
	// Both the millisecond int and time.Duration conversion must fit.
	if p.DelaySeconds < 0 || p.DelaySeconds > int(^uint(0)>>1)/1000 ||
		int64(p.DelaySeconds) > int64(1<<63-1)/int64(time.Second) {
		return errors.New("invalid value in header delay supplied")
	}
	return nil
}

type paramFilesRestore struct {
	Request      *http.Request
	Id           string `header:"id" required:"true"`
	foundHeaders map[string]bool
}

func (p *paramFilesRestore) ProcessParameter(r *http.Request) error {
	p.Request = r
	return nil
}

type paramAuthCreate struct {
	FriendlyName     string `header:"friendlyName" supportBase64:"true"`
	BasicPermissions bool   `header:"basicPermissions"`
	foundHeaders     map[string]bool
}

func (p *paramAuthCreate) ProcessParameter(_ *http.Request) error {
	return validateApiKeyName(p.FriendlyName)
}

type paramAuthFriendlyName struct {
	KeyId        string `header:"targetKey" required:"true"`
	FriendlyName string `header:"friendlyName" required:"true" supportBase64:"true"`
	foundHeaders map[string]bool
}

func (p *paramAuthFriendlyName) ProcessParameter(_ *http.Request) error {
	return validateApiKeyName(p.FriendlyName)
}

type paramAuthModify struct {
	KeyId              string `header:"targetKey" required:"true"`
	permissionRaw      string `header:"permission" required:"true"`
	permissionModifier string `header:"permissionModifier" required:"true"`
	Permission         models.ApiPermission
	GrantPermission    bool
	foundHeaders       map[string]bool
}

func (p *paramAuthModify) ProcessParameter(_ *http.Request) error {
	permission, err := models.ApiPermissionFromString(p.permissionRaw)
	if err != nil {
		return err
	}
	p.Permission = permission
	switch strings.ToUpper(p.permissionModifier) {
	case "GRANT":
		p.GrantPermission = true
	case "REVOKE":
		p.GrantPermission = false
	default:
		return errors.New("invalid permission modifier")
	}
	return nil
}

type paramAuthDelete struct {
	KeyId        string `header:"targetKey" required:"true"`
	foundHeaders map[string]bool
}

func (p *paramAuthDelete) ProcessParameter(_ *http.Request) error { return nil }

type paramUserCreate struct {
	Username     string `header:"username" required:"true" supportBase64:"true"`
	foundHeaders map[string]bool
}

func (p *paramUserCreate) ProcessParameter(_ *http.Request) error {
	return validateDisplayName(p.Username)
}

// Encoded header values must remain valid display text, including in audit logs.
func validateDisplayName(name string) error {
	if !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return errors.New("name must be valid UTF-8 without control characters")
	}
	return nil
}

type paramUserChangeRank struct {
	Id           int    `header:"userid" required:"true"`
	newRankRaw   string `header:"newRank" required:"true"`
	NewRank      models.UserRank
	foundHeaders map[string]bool
}

func (p *paramUserChangeRank) ProcessParameter(_ *http.Request) error {
	switch strings.ToLower(p.newRankRaw) {
	case "admin":
		p.NewRank = models.UserLevelAdmin
	case "user":
		p.NewRank = models.UserLevelUser
	default:
		return errors.New("invalid rank")
	}
	return nil
}

type paramUserDelete struct {
	Request          *http.Request
	Id               int    `header:"userid" required:"true"`
	DeleteFiles      bool   `header:"deleteFiles"`
	TransferToSelf   bool   `header:"transferToSelf"`
	FileOperationKey string `header:"fileOperationKey"`
	foundHeaders     map[string]bool
}

func (p *paramUserDelete) ProcessParameter(r *http.Request) error {
	p.Request = r
	return nil
}

type paramUserModify struct {
	Id                 int `header:"userid" required:"true"`
	Permission         models.UserPermission
	permissionRaw      string `header:"userpermission" required:"true"`
	permissionModifier string `header:"permissionModifier" required:"true"`
	GrantPermission    bool
	foundHeaders       map[string]bool
}

func (p *paramUserModify) ProcessParameter(_ *http.Request) error {
	switch strings.ToUpper(p.permissionRaw) {
	case "PERM_REPLACE":
		p.Permission = models.UserPermReplaceUploads
	case "PERM_LIST":
		p.Permission = models.UserPermListOtherUploads
	case "PERM_EDIT":
		p.Permission = models.UserPermEditOtherUploads
	case "PERM_REPLACE_OTHER":
		p.Permission = models.UserPermReplaceOtherUploads
	case "PERM_DELETE":
		p.Permission = models.UserPermDeleteOtherUploads
	case "PERM_LOGS":
		p.Permission = models.UserPermManageLogs
	case "PERM_API":
		p.Permission = models.UserPermManageApiKeys
	case "PERM_USERS":
		p.Permission = models.UserPermManageUsers
	case "PERM_GUEST_UPLOAD":
		p.Permission = models.UserPermGuestUploads
	default:
		return errors.New("invalid permission")
	}
	switch strings.ToUpper(p.permissionModifier) {
	case "GRANT":
		p.GrantPermission = true
	case "REVOKE":
		p.GrantPermission = false
	default:
		return errors.New("invalid permission modifier")
	}
	return nil
}

type paramUserResetPw struct {
	Id           int  `header:"userid"  required:"true"`
	NewPassword  bool `header:"generateNewPassword"`
	foundHeaders map[string]bool
}

func (p *paramUserResetPw) ProcessParameter(_ *http.Request) error { return nil }

type paramE2eAcquire struct{ Request *http.Request }

func (p *paramE2eAcquire) ProcessParameter(r *http.Request) error { p.Request = r; return nil }

type paramE2eLease struct {
	Request      *http.Request
	LeaseToken   string `header:"e2eLease" required:"true"`
	foundHeaders map[string]bool
}

func (p *paramE2eLease) ProcessParameter(r *http.Request) error {
	p.Request = r
	if len(p.LeaseToken) > 128 {
		return errors.New("invalid E2E lease")
	}
	return nil
}

type paramE2eStore struct {
	Request       *http.Request
	LeaseToken    string `header:"e2eLease" required:"true"`
	EncryptedInfo models.E2EInfoEncrypted
	foundHeaders  map[string]bool
}

func (p *paramE2eStore) ProcessParameter(r *http.Request) error {
	p.Request = r
	if len(p.LeaseToken) > 128 {
		return errors.New("invalid E2E lease")
	}
	const maxBodySize = 5 * 1024 * 1024 // 5MB in bytes
	bodyReader := http.MaxBytesReader(nil, r.Body, maxBodySize)

	type expectedInput struct {
		Content string `json:"content"`
	}
	var input expectedInput

	err := json.NewDecoder(bodyReader).Decode(&input)
	if err != nil {
		// If body is larger than 5MB, this will be returned here as an error
		return err
	}

	content, err := base64.StdEncoding.DecodeString(input.Content)
	if err != nil {
		return err
	}
	return json.Unmarshal(content, &p.EncryptedInfo)
}

type paramLogsDelete struct {
	Timestamp    int64 `header:"timestamp"`
	Request      *http.Request
	foundHeaders map[string]bool
}

func (p *paramLogsDelete) ProcessParameter(r *http.Request) error {
	p.Request = r
	return nil
}

type paramNotifyPlain struct {
	Request *http.Request
}

func (p *paramNotifyPlain) ProcessParameter(r *http.Request) error {
	p.Request = r
	return nil
}

type paramNotifyEmailRequest struct {
	Request      *http.Request
	Email        string `header:"email" required:"true"`
	Language     string `header:"language"`
	foundHeaders map[string]bool
}

func (p *paramNotifyEmailRequest) ProcessParameter(r *http.Request) error {
	p.Request = r
	if len(p.Email) > 320 || len(p.Language) > 16 {
		return errors.New("invalid email or language")
	}
	return nil
}

type paramNotifyEmailVerify struct {
	Request      *http.Request
	Code         string `header:"code" required:"true"`
	foundHeaders map[string]bool
}

func (p *paramNotifyEmailVerify) ProcessParameter(r *http.Request) error {
	p.Request = r
	if len(p.Code) > 16 {
		return errors.New("invalid code")
	}
	return nil
}

type paramNotifyEmailLanguage struct {
	Request      *http.Request
	Language     string `header:"language"`
	foundHeaders map[string]bool
}

func (p *paramNotifyEmailLanguage) ProcessParameter(r *http.Request) error {
	p.Request = r
	return nil
}

type paramNotifySubscription struct {
	Request      *http.Request
	Id           string `header:"id" required:"true"`
	Enabled      bool   `header:"enabled" required:"true"`
	foundHeaders map[string]bool
}

func (p *paramNotifySubscription) ProcessParameter(r *http.Request) error {
	p.Request = r
	if p.Id == "" || len(p.Id) > 128 {
		return errors.New("invalid file request id")
	}
	return nil
}

type paramNotifyRequestStatus struct {
	Request      *http.Request
	Ids          string `header:"ids" required:"true"`
	IdList       []string
	foundHeaders map[string]bool
}

func (p *paramNotifyRequestStatus) ProcessParameter(r *http.Request) error {
	p.Request = r
	if len(p.Ids) > 100*130 {
		return errors.New("too many file request ids")
	}
	for _, id := range strings.Split(p.Ids, ",") {
		if id = strings.TrimSpace(id); id != "" {
			p.IdList = append(p.IdList, id)
		}
	}
	if len(p.IdList) > 100 {
		return errors.New("too many file request ids")
	}
	return nil
}

type paramNotifyAdminSettings struct {
	Request         *http.Request
	Enabled         bool `header:"enabled" required:"true"`
	ShowRequestName bool `header:"showRequestName" required:"true"`
	foundHeaders    map[string]bool
}

func (p *paramNotifyAdminSettings) ProcessParameter(r *http.Request) error {
	p.Request = r
	return nil
}

type paramLogsGet struct {
	Timestamp    int64 `header:"timestamp"`
	foundHeaders map[string]bool
}

func (p *paramLogsGet) ProcessParameter(_ *http.Request) error {
	return nil
}

type paramChunkAdd struct {
	Request *http.Request
}

func (p *paramChunkAdd) ProcessParameter(r *http.Request) error {
	p.Request = r
	return nil
}

func (p *paramChunkAdd) GetRequest() *http.Request {
	return p.Request
}

type paramChunkUploadRequestAdd struct {
	Request       *http.Request
	FileRequestId string `header:"fileRequestId" required:"true"`
	foundHeaders  map[string]bool
}

func (p *paramChunkUploadRequestAdd) ProcessParameter(r *http.Request) error {
	p.Request = r
	return nil
}
func (p *paramChunkUploadRequestAdd) GetRequest() *http.Request {
	return p.Request
}

type paramChunkComplete struct {
	Request            *http.Request
	Uuid               string `header:"uuid" required:"true"`
	FileName           string `header:"filename" required:"true" supportBase64:"true"`
	FileSize           int64  `header:"filesize" required:"true"`
	RealSize           int64  `header:"realsize" unpublished:"true"` // not published in API documentation
	ContentType        string `header:"contenttype"`
	AllowedDownloads   int    `header:"allowedDownloads"`
	ExpiryDays         int    `header:"expiryDays"`
	Password           string `header:"password"`
	IsE2E              bool   `header:"isE2E" unpublished:"true"` // not published in API documentation
	IsNonBlocking      bool   `header:"nonblocking"`
	UnlimitedDownloads bool
	UnlimitedTime      bool
	FileHeader         chunking.FileHeader
	foundHeaders       map[string]bool
}

func (p *paramChunkComplete) ProcessParameter(r *http.Request) error {
	p.Request = r

	if !p.foundHeaders["realsize"] {
		if !p.IsE2E {
			p.RealSize = p.FileSize
		} else {
			return errors.New("e2e set, but realsize not submitted")
		}
	}

	if p.AllowedDownloads == 0 {
		if p.foundHeaders["allowedDownloads"] {
			p.UnlimitedDownloads = true
		} else {
			p.AllowedDownloads = 1
		}
	}

	if p.ExpiryDays == 0 {
		if p.foundHeaders["expiryDays"] {
			p.UnlimitedTime = true
		} else {
			p.ExpiryDays = 5
		}
	} else {
		if p.ExpiryDays > 100000 {
			p.UnlimitedTime = true
		}
	}

	p.FileName = helper.SanitiseFilename(p.FileName)
	p.ContentType = helper.SanitiseContentType(p.ContentType)
	p.FileHeader = chunking.FileHeader{
		Filename:    p.FileName,
		ContentType: p.ContentType,
		Size:        p.FileSize,
	}
	return nil
}

type paramChunkReserve struct {
	Request      *http.Request
	Id           string `header:"id" required:"true"`
	foundHeaders map[string]bool
}

func (p *paramChunkReserve) ProcessParameter(r *http.Request) error {
	p.Request = r
	return nil
}

type paramChunkUnreserve struct {
	Request      *http.Request
	Id           string `header:"id" required:"true"`
	Uuid         string `header:"uuid" required:"true"`
	foundHeaders map[string]bool
}

func (p *paramChunkUnreserve) ProcessParameter(r *http.Request) error {
	p.Request = r
	return nil
}

type paramChunkUploadRequestComplete struct {
	Request       *http.Request
	Uuid          string `header:"uuid" required:"true"`
	FileName      string `header:"filename" required:"true" supportBase64:"true"`
	FileRequestId string `header:"fileRequestId" required:"true"`
	FileSize      int64  `header:"filesize" required:"true"`
	ContentType   string `header:"contenttype"`
	IsNonBlocking bool   `header:"nonblocking"`
	ApiKey        string `header:"apikey" unpublished:"true"` // not published in API documentation
	FileHeader    chunking.FileHeader
	foundHeaders  map[string]bool
}

func (p *paramChunkUploadRequestComplete) ProcessParameter(r *http.Request) error {
	p.Request = r
	p.ContentType = helper.SanitiseContentType(p.ContentType)
	p.FileName = helper.SanitiseFilename(p.FileName)
	p.FileHeader = chunking.FileHeader{
		Filename:    p.FileName,
		ContentType: p.ContentType,
		Size:        p.FileSize,
	}
	return nil
}

type paramURequestDelete struct {
	Request      *http.Request
	Id           string `header:"id" required:"true"`
	foundHeaders map[string]bool
}

func (p *paramURequestDelete) ProcessParameter(r *http.Request) error {
	p.Request = r
	return nil
}

type paramURequestSave struct {
	Request               *http.Request
	Id                    string `header:"id"`
	Name                  string `header:"name" supportBase64:"true"`
	Notes                 string `header:"notes" supportBase64:"true"`
	Expiry                int64  `header:"expiry"`
	MaxFiles              int    `header:"maxfiles"`
	MaxSizeMb             int    `header:"maxsize"`
	AllowedDownloads      int    `header:"allowedDownloads"`
	IsAllowedDownloadsSet bool
	IsNameSet             bool
	IsExpirySet           bool
	IsMaxFilesSet         bool
	IsMaxSizeSet          bool
	IsNotesSet            bool

	foundHeaders map[string]bool
}

func (p *paramURequestSave) ProcessParameter(r *http.Request) error {
	p.Request = r
	if p.foundHeaders["allowedDownloads"] {
		p.IsAllowedDownloadsSet = true
		if p.AllowedDownloads < 1 || p.AllowedDownloads > 10 {
			return errors.New("allowedDownloads must be an integer from 1 to 10")
		}
	}
	if p.foundHeaders["name"] {
		p.IsNameSet = true
	}
	if p.foundHeaders["expiry"] {
		p.IsExpirySet = true
	}
	if p.foundHeaders["maxfiles"] {
		p.IsMaxFilesSet = true
	}
	if p.foundHeaders["maxsize"] {
		p.IsMaxSizeSet = true
	}
	if p.foundHeaders["notes"] {
		p.IsNotesSet = true
	}
	return nil
}

type paramURequestListSingle struct {
	Id string
}

func (p *paramURequestListSingle) ProcessParameter(r *http.Request) error {
	url := parseRequestUrl(r)
	p.Id = strings.TrimPrefix(url, "/uploadrequest/list/")
	return nil
}

func checkHeaderExists(r *http.Request, key string, isRequired, isString bool) (bool, error) {
	// Both generated API-key name parsers call this before base64 decoding.
	if key == "friendlyName" {
		name := r.Header.Get(key)
		limit := models.MaxApiKeyNameBytes
		if strings.HasPrefix(name, "base64:") {
			limit = len("base64:") + base64.StdEncoding.EncodedLen(limit)
		}
		if len(name) > limit {
			return false, errors.New("API key name exceeds 256 UTF-8 bytes")
		}
	}
	if r.Header.Get(key) != "" {
		return true, nil
	}
	if isRequired {
		return false, errors.New("header " + key + " is required")
	}
	if isString {
		return len(r.Header.Values(key)) > 0, nil
	}
	return false, nil
}

func parseHeaderBool(r *http.Request, key string) (bool, error) {
	value, err := strconv.ParseBool(r.Header.Get(key))
	if err != nil {
		return false, err
	}
	return value, nil
}

func parseHeaderInt64(r *http.Request, key string) (int64, error) {
	value, err := strconv.ParseInt(r.Header.Get(key), 10, 64)
	if err != nil {
		return 0, err
	}
	return value, nil
}

func parseHeaderInt(r *http.Request, key string) (int, error) {
	value, err := strconv.Atoi(r.Header.Get(key))
	if err != nil {
		return 0, err
	}
	return value, nil
}

type paramURequestPage struct {
	Request *http.Request
	Before  string
	Limit   int
}

func (p *paramURequestPage) ProcessParameter(r *http.Request) error {
	p.Request = r
	p.Limit = 50
	p.Before = r.URL.Query().Get("before")
	if p.Before != "" {
		if _, _, e := models.ParseFileRequestCursor(p.Before); e != nil {
			return e
		}
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 || n > 100 {
			return errors.New("invalid page size")
		}
		p.Limit = n
	}
	return nil
}
