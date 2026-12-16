package interceptors

// Role represents an access level required to call a gRPC method.
type Role int

const (
	RoleUser  Role = iota // any authenticated user
	RoleAdmin             // admin only
)

// RBACConfig holds the method-to-role mapping and public (unauthenticated) methods.
type RBACConfig struct {
	PublicMethods map[string]bool
	MethodRoles   map[string]Role
	// PluginMethodScopes is the ALLOWLIST of public-API methods a scoped plugin
	// token may call, mapping each to the plugin scope required (empty string =
	// allowed for any plugin token). It is enforced DENY-BY-DEFAULT: a plugin
	// token calling any method NOT in this map is rejected. This is what makes a
	// granted permission actually enforced (the manifest/consent is otherwise
	// cosmetic on the public API). Starts empty - plugins reach no public-API
	// method until a grantable capability adds an explicit entry.
	PluginMethodScopes map[string]string
}

// DefaultRBACConfig returns the built-in RBAC policy.
func DefaultRBACConfig() RBACConfig {
	return RBACConfig{
		PublicMethods: map[string]bool{
			"/evey.v1.UserService/Login":                 true,
			"/evey.v1.UserService/RefreshToken":          true,
			"/evey.v1.UserService/RegisterWithInvite":    true,
			"/evey.v1.UserService/ValidateInvite":        true,
			"/evey.v1.AdminSystemService/SetupWizard":    true,
			"/evey.v1.AdminSystemService/GetSetupStatus": true,
			"/evey.v1.UserService/InitiateQuickConnect":  true,
			"/evey.v1.UserService/CheckQuickConnect":     true,
			"/evey.v1.UserService/RequestPasswordReset":  true,
			"/evey.v1.UserService/ResetPassword":         true,
		},
		MethodRoles: map[string]Role{
			"/evey.v1.AdminSystemService/GetSystemInfo":                RoleAdmin,
			"/evey.v1.AdminSystemService/StartLoadTest":                RoleAdmin,
			"/evey.v1.AdminSystemService/GetLoadTestStatus":            RoleAdmin,
			"/evey.v1.AdminSystemService/CancelLoadTest":               RoleAdmin,
			"/evey.v1.AdminSystemService/RestartServer":                RoleAdmin,
			"/evey.v1.PresenceService/ListOnline":                      RoleAdmin,
			"/evey.v1.AdminSystemService/GetServerConfig":              RoleAdmin,
			"/evey.v1.AdminSystemService/UpdateServerConfig":           RoleAdmin,
			"/evey.v1.AdminSystemService/GetDashboard":                 RoleAdmin,
			"/evey.v1.AdminTaskService/ListScheduledTasks":             RoleAdmin,
			"/evey.v1.AdminTaskService/UpdateScheduledTask":            RoleAdmin,
			"/evey.v1.AdminTaskService/RunScheduledTask":               RoleAdmin,
			"/evey.v1.AdminSessionService/GetAuditLog":                 RoleAdmin,
			"/evey.v1.AdminSessionService/ListActiveSessions":          RoleAdmin,
			"/evey.v1.AdminSessionService/KillSession":                 RoleAdmin,
			"/evey.v1.AdminSessionService/SendSessionCommand":          RoleAdmin,
			"/evey.v1.AdminSessionService/SendCastReceiverCommand":     RoleAdmin,
			"/evey.v1.QoESessionService/ListQoESessions":               RoleAdmin,
			"/evey.v1.QoESessionService/GetQoESession":                 RoleAdmin,
			"/evey.v1.UserService/CreateInviteLink":                    RoleAdmin,
			"/evey.v1.AdminPluginService/ListPluginRuntimes":           RoleAdmin,
			"/evey.v1.AdminPluginService/AddPluginRuntime":             RoleAdmin,
			"/evey.v1.AdminPluginService/RemovePluginRuntime":          RoleAdmin,
			"/evey.v1.AdminPluginService/InstallPlugin":                RoleAdmin,
			"/evey.v1.AdminPluginService/UninstallPlugin":              RoleAdmin,
			"/evey.v1.AdminPluginService/PreviewPluginUpdate":          RoleAdmin,
			"/evey.v1.AdminPluginService/ApplyPluginUpdate":            RoleAdmin,
			"/evey.v1.AdminPluginService/SetPluginUpdateFollow":        RoleAdmin,
			"/evey.v1.AdminPluginService/SetPluginUiMode":              RoleAdmin,
			"/evey.v1.AdminPluginService/CheckPluginUpdate":            RoleAdmin,
			"/evey.v1.AdminPluginService/EnablePlugin":                 RoleAdmin,
			"/evey.v1.AdminPluginService/DisablePlugin":                RoleAdmin,
			"/evey.v1.AdminPluginService/ListPlugins":                  RoleAdmin,
			"/evey.v1.AdminPluginService/GetPluginConfig":              RoleAdmin,
			"/evey.v1.AdminPluginService/UpdatePluginConfig":           RoleAdmin,
			"/evey.v1.AdminPluginService/GetPluginLogs":                RoleAdmin,
			"/evey.v1.AdminPluginService/GetPluginResourceLimits":      RoleAdmin,
			"/evey.v1.AdminPluginService/UpdatePluginResourceLimits":   RoleAdmin,
			"/evey.v1.AdminPluginService/GetPluginMetadataSettings":    RoleAdmin,
			"/evey.v1.AdminPluginService/UpdatePluginMetadataSettings": RoleAdmin,
			"/evey.v1.AdminPluginService/RefreshPluginMetadata":        RoleAdmin,
			"/evey.v1.AdminPluginService/ListPluginLanDestinations":    RoleAdmin,
			"/evey.v1.AdminPluginService/GetPluginLanDestination":      RoleAdmin,
			"/evey.v1.AdminPluginService/ProbePluginLanDestination":    RoleAdmin,
			"/evey.v1.AdminPluginService/SetPluginLanDestination":      RoleAdmin,
			"/evey.v1.AdminPluginService/ListHistoryImportSourceUsers": RoleAdmin,
			"/evey.v1.AdminPluginService/GetHistoryImportMapping":      RoleAdmin,
			"/evey.v1.AdminPluginService/SetHistoryImportMapping":      RoleAdmin,
			"/evey.v1.AdminPluginService/StartHistoryImportPreview":    RoleAdmin,
			"/evey.v1.AdminPluginService/GetHistoryImportPreview":      RoleAdmin,
			"/evey.v1.AdminPluginService/ApplyHistoryImport":           RoleAdmin,
			"/evey.v1.AdminPluginService/DiscardHistoryImportPreview":  RoleAdmin,
			"/evey.v1.AdminPluginService/GetHistoryImportStatus":       RoleAdmin,
			"/evey.v1.AdminPluginService/ListTrustedPublishers":        RoleAdmin,
			"/evey.v1.AdminPluginService/AddTrustedPublisher":          RoleAdmin,
			"/evey.v1.AdminPluginService/RemoveTrustedPublisher":       RoleAdmin,
			// Note: IssuePluginToken intentionally absent from MethodRoles -
			// it resolves to the default RoleUser since iframe plugin consumers
			// (any authenticated user) need to mint tokens. Scopes are filtered
			// via FilterPluginScopes in the service layer (admin/system stripped).
			"/evey.v1.AdminMediaService/RefreshAllMetadata":                 RoleAdmin,
			"/evey.v1.AdminMediaService/RelinkCollections":                  RoleAdmin,
			"/evey.v1.AdminMediaService/MatchOrphansInLibrary":              RoleAdmin,
			"/evey.v1.AdminMediaService/GenerateAllTrickplays":              RoleAdmin,
			"/evey.v1.AdminMediaService/DeleteMediaItem":                    RoleAdmin,
			"/evey.v1.AdminMediaService/TrashMediaItem":                     RoleAdmin,
			"/evey.v1.AdminMediaService/RestoreTrashedMedia":                RoleAdmin,
			"/evey.v1.AdminMediaService/ListTrashedMedia":                   RoleAdmin,
			"/evey.v1.AdminMediaService/PreviewTrashMedia":                  RoleAdmin,
			"/evey.v1.AdminMediaService/TrashMediaItems":                    RoleAdmin,
			"/evey.v1.AdminMediaService/PreviewMergeSeries":                 RoleAdmin,
			"/evey.v1.AdminMediaService/MergeSeries":                        RoleAdmin,
			"/evey.v1.AdminMediaService/RestoreTrashedMediaBatch":           RoleAdmin,
			"/evey.v1.AdminMediaService/PurgeTrashedMedia":                  RoleAdmin,
			"/evey.v1.AdminMediaService/ScanSeekIndex":                      RoleAdmin,
			"/evey.v1.AdminMediaService/StartSeekIndexScan":                 RoleAdmin,
			"/evey.v1.AdminMediaService/GetSeekIndexJob":                    RoleAdmin,
			"/evey.v1.AdminMediaService/CancelSeekIndexJob":                 RoleAdmin,
			"/evey.v1.AdminMediaService/ReindexMediaSeekIndex":              RoleAdmin,
			"/evey.v1.AdminMediaService/RollbackMediaSeekIndex":             RoleAdmin,
			"/evey.v1.AdminMediaService/ReindexLibrarySeekIndex":            RoleAdmin,
			"/evey.v1.AdminMediaService/RollbackLibrarySeekIndex":           RoleAdmin,
			"/evey.v1.AdminMediaService/DeleteSeekIndexBackup":              RoleAdmin,
			"/evey.v1.AdminMediaService/AckSeekIndexMedia":                  RoleAdmin,
			"/evey.v1.AdminMediaService/GetMediaRepairHistory":              RoleAdmin,
			"/evey.v1.AdminMediaService/ApplyAudioShift":                    RoleAdmin,
			"/evey.v1.AdminMediaService/UndoMediaRepair":                    RoleAdmin,
			"/evey.v1.AdminMediaService/ListMediaRepairs":                   RoleAdmin,
			"/evey.v1.AdminMediaService/AckSeekIndexGroup":                  RoleAdmin,
			"/evey.v1.AdminMediaService/FixContainerMedia":                  RoleAdmin,
			"/evey.v1.AdminMediaService/ReinterleaveMedia":                  RoleAdmin,
			"/evey.v1.AdminMediaService/PurgeSeekIndexBackups":              RoleAdmin,
			"/evey.v1.AdminMediaService/RemuxAudioMedia":                    RoleAdmin,
			"/evey.v1.AdminMediaService/RemuxAudioLibrary":                  RoleAdmin,
			"/evey.v1.AutomationService/ListAutomationTriggers":             RoleAdmin,
			"/evey.v1.AutomationService/ListAutomations":                    RoleAdmin,
			"/evey.v1.AutomationService/ProbeAutomationTarget":              RoleAdmin,
			"/evey.v1.AutomationService/PreviewAutomation":                  RoleAdmin,
			"/evey.v1.AutomationService/SaveAutomation":                     RoleAdmin,
			"/evey.v1.AutomationService/SetAutomationEnabled":               RoleAdmin,
			"/evey.v1.AutomationService/DeleteAutomation":                   RoleAdmin,
			"/evey.v1.AutomationService/TestAutomation":                     RoleAdmin,
			"/evey.v1.AutomationService/ListAutomationDeliveries":           RoleAdmin,
			"/evey.v1.AutomationService/ResendAutomationDelivery":           RoleAdmin,
			"/evey.v1.WebhookService/CreateWebhook":                         RoleAdmin,
			"/evey.v1.WebhookService/ListWebhooks":                          RoleAdmin,
			"/evey.v1.WebhookService/UpdateWebhook":                         RoleAdmin,
			"/evey.v1.WebhookService/DeleteWebhook":                         RoleAdmin,
			"/evey.v1.WebhookService/ListWebhookDeliveries":                 RoleAdmin,
			"/evey.v1.UserService/CreateUser":                               RoleAdmin,
			"/evey.v1.UserService/ImpersonateUser":                          RoleAdmin,
			"/evey.v1.UserService/DeleteUser":                               RoleAdmin,
			"/evey.v1.UserService/DisableUser":                              RoleAdmin,
			"/evey.v1.UserService/EnableUser":                               RoleAdmin,
			"/evey.v1.UserService/ListUsers":                                RoleAdmin,
			"/evey.v1.UserService/ListAllProfiles":                          RoleAdmin,
			"/evey.v1.UserService/SetDefaultProfile":                        RoleAdmin,
			"/evey.v1.UserService/CreateAPIKey":                             RoleAdmin,
			"/evey.v1.UserService/ListAPIKeys":                              RoleAdmin,
			"/evey.v1.UserService/RevokeAPIKey":                             RoleAdmin,
			"/evey.v1.LibraryService/CreateLibrary":                         RoleAdmin,
			"/evey.v1.LibraryService/UpdateLibrary":                         RoleAdmin,
			"/evey.v1.LibraryService/DeleteLibrary":                         RoleAdmin,
			"/evey.v1.LibraryService/ScanLibrary":                           RoleAdmin,
			"/evey.v1.MusicService/DeleteTrack":                             RoleAdmin,
			"/evey.v1.MusicService/ScanMusicDirectory":                      RoleAdmin,
			"/evey.v1.FeedService/GetAdminFeedConfigs":                      RoleAdmin,
			"/evey.v1.FeedService/UpdateAdminFeedConfig":                    RoleAdmin,
			"/evey.v1.FeedService/BatchUpdateAdminFeedConfigs":              RoleAdmin,
			"/evey.v1.NotificationService/GetGlobalNotificationSettings":    RoleAdmin,
			"/evey.v1.NotificationService/UpdateGlobalNotificationSettings": RoleAdmin,
			"/evey.v1.NotificationService/ListAdminNotifications":           RoleAdmin,
			"/evey.v1.ActivityService/GetServerStats":                       RoleAdmin,
			"/evey.v1.ActivityService/ListServerMetrics":                    RoleAdmin,
			"/evey.v1.AdminMediaRequestService/ListRequests":                RoleAdmin,
			"/evey.v1.AdminMediaRequestService/AnswerRequest":               RoleAdmin,
			"/evey.v1.AdminMediaRequestService/PreviewMissingRequests":      RoleAdmin,
			"/evey.v1.AdminMediaRequestService/CreateApprovedRequests":      RoleAdmin,
			"/evey.v1.AdminMediaRequestService/GetAccessSettings":           RoleAdmin,
			"/evey.v1.AdminMediaRequestService/SetAccessDefault":            RoleAdmin,
			"/evey.v1.AdminMediaRequestService/SetUserAccess":               RoleAdmin,
			"/evey.v1.AdminMediaRequestService/GetFulfillerSettings":        RoleAdmin,
			"/evey.v1.AdminMediaRequestService/SetFulfiller":                RoleAdmin,
			"/evey.v1.AdminMediaRequestService/ResendFulfillment":           RoleAdmin,
			"/evey.v1.AdminMediaRequestService/ConfirmFulfillment":          RoleAdmin,
			// MetadataService is intentionally NOT gated to admin: editing
			// metadata is a per-item action, gated inside the handler via
			// checkMediaItemAccess so a non-admin can only refresh / override
			// items in libraries they actually have access to.
			"/evey.v1.MKVService/GetContainerInfo": RoleAdmin,
			"/evey.v1.MKVService/ListTracks":       RoleAdmin,
			"/evey.v1.MKVService/ExtractTrack":     RoleAdmin,
			"/evey.v1.MKVService/MuxContainer":     RoleAdmin,
			"/evey.v1.MKVService/DemuxContainer":   RoleAdmin,
			"/evey.v1.MKVService/AddTrack":         RoleAdmin,
			"/evey.v1.MKVService/RemoveTrack":      RoleAdmin,
			// ListAttachments reads arbitrary filesystem paths; ExtractAttachment
			// also WRITES the attachment to a caller-supplied OutputPath (arbitrary
			// file write). Neither is used by the player, so gate both to admin.
			// ListChapters is intentionally NOT here: the player's MKV chapter /
			// skip-intro fallback calls it for regular users. It is instead gated
			// in-handler (mkvHandler.checkPathAccess) so a non-admin can only read
			// chapters for files in libraries they have access to.
			"/evey.v1.MKVService/ListAttachments":   RoleAdmin,
			"/evey.v1.MKVService/ExtractAttachment": RoleAdmin,
			// Share links generate a PUBLIC (unauthenticated) download URL, so
			// only admins may create/list/revoke them. ValidateShareLink stays
			// non-admin (harmless metadata); the public download itself is an
			// unauthenticated HTTP route guarded by the uuid token.
			"/evey.v1.ShareService/CreateShareLink":            RoleAdmin,
			"/evey.v1.ShareService/ListShareLinks":             RoleAdmin,
			"/evey.v1.ShareService/RevokeShareLink":            RoleAdmin,
			"/evey.v1.TranscodingService/StopTranscode":        RoleAdmin,
			"/evey.v1.TranscodingService/ListActiveTranscodes": RoleAdmin,
			// DetectHardware probes the host's encoders (CPU spawn + capability
			// disclosure) and has no client caller - gate it to admin so a regular
			// authenticated user cannot trigger a hardware probe / enumerate GPUs.
			"/evey.v1.TranscodingService/DetectHardware": RoleAdmin,
			// Transcode-profile CRUD configures server-wide encode ladders. The
			// handler does not implement them yet (UnimplementedServer), but they
			// are reachable at the RBAC layer - gate to admin so they ship gated.
			"/evey.v1.TranscodingService/CreateTranscodeProfile":       RoleAdmin,
			"/evey.v1.TranscodingService/UpdateTranscodeProfile":       RoleAdmin,
			"/evey.v1.TranscodingService/DeleteTranscodeProfile":       RoleAdmin,
			"/evey.v1.TranscodeCacheService/GetTranscodeCache":         RoleAdmin,
			"/evey.v1.TranscodeCacheService/ClearTranscodeCache":       RoleAdmin,
			"/evey.v1.TranscodeCacheService/DeleteTranscodeCacheFile":  RoleAdmin,
			"/evey.v1.BackupService/CreateBackup":                      RoleAdmin,
			"/evey.v1.BackupService/ListBackups":                       RoleAdmin,
			"/evey.v1.BackupService/DeleteBackup":                      RoleAdmin,
			"/evey.v1.BackupScheduleService/GetBackupSchedule":         RoleAdmin,
			"/evey.v1.BackupScheduleService/UpdateBackupSchedule":      RoleAdmin,
			"/evey.v1.BackupScheduleService/RunBackupNow":              RoleAdmin,
			"/evey.v1.RemoteAccessService/GetRemoteAccess":             RoleAdmin,
			"/evey.v1.RemoteAccessService/UpdateRemoteAccess":          RoleAdmin,
			"/evey.v1.RemoteAccessService/GetNetworkInfo":              RoleAdmin,
			"/evey.v1.PlaybackSettingsService/UpdatePlaybackSettings":  RoleAdmin,
			"/evey.v1.LibraryAccessService/GetUserLibraryAccess":       RoleAdmin,
			"/evey.v1.LibraryAccessService/SetUserLibraryAccess":       RoleAdmin,
			"/evey.v1.LibraryAccessService/RevokeAllUserLibraryAccess": RoleAdmin,
			"/evey.v1.ServerConfigService/GetServerConfigEntry":        RoleAdmin,
			"/evey.v1.ServerConfigService/SetServerConfigEntry":        RoleAdmin,
			"/evey.v1.ServerConfigService/ListServerConfigEntries":     RoleAdmin,
			"/evey.v1.ServerConfigService/DeleteServerConfigEntry":     RoleAdmin,
			"/evey.v1.CollectionService/DeleteCollection":              RoleAdmin,
			"/evey.v1.CollectionService/CreateCollection":              RoleAdmin,
			"/evey.v1.CollectionService/UpdateCollection":              RoleAdmin,
			"/evey.v1.CollectionService/AddCollectionItem":             RoleAdmin,
			"/evey.v1.CollectionService/RemoveCollectionItem":          RoleAdmin,
			"/evey.v1.CollectionService/ReorderCollectionItems":        RoleAdmin,
			"/evey.v1.PhotoService/DeletePhoto":                        RoleAdmin,
			"/evey.v1.AdminIntroService/InvalidateIntroCache":          RoleAdmin,
			"/evey.v1.AdminIntroService/BackfillIntroDetection":        RoleAdmin,
		},
		// Deny-by-default: a scoped plugin token can call ONLY these public-API
		// methods, and only if it carries the mapped scope. (Server branding is
		// already reachable via the public GetSetupStatus method, which the
		// PublicMethods check allows before the plugin path.)
		PluginMethodScopes: map[string]string{
			"/evey.v1.LibraryService/GetPublicMediaItem":   "public",
			"/evey.v1.LibraryService/ListPublicMediaItems": "public",
			"/evey.v1.LibraryService/GetCatalogGaps":       "media.gaps",
			"/evey.v1.PluginUserDataService/GetPref":       "prefs",
			"/evey.v1.PluginUserDataService/SetPref":       "prefs",
			"/evey.v1.PluginUserDataService/DeletePref":    "prefs",
			"/evey.v1.PluginUserDataService/ListPrefs":     "prefs",
		},
	}
}
