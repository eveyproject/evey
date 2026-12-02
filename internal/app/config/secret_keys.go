package config

// The credentials the server keeps in server_config that are not defined in
// a package of their own: the metadata and subtitle providers' API keys,
// read at boot by the wiring, and the Web Push private key. Each one is a
// declared secret (RegisterSecretKey).
var (
	KeyTMDBAPIKey          = RegisterSecretKey("api.tmdb_key")
	KeyOMDbAPIKey          = RegisterSecretKey("api.omdb_key")
	KeyOpenSubtitlesAPIKey = RegisterSecretKey("api.opensubtitles_key")
	KeyIntroDBAPIKey       = RegisterSecretKey("api.tidb_key")
	KeyVAPIDPrivateKey     = RegisterSecretKey("vapid.private_key") //nolint:gosec // G101: a config key name, not a credential
)
