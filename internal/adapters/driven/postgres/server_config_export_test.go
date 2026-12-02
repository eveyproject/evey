package postgres

// The server_config helpers, for the external tests.
var (
	ConfigValue            = configValue
	PutConfigValue         = putConfigValue
	PutConfigValueIfAbsent = putConfigValueIfAbsent
	DeleteConfigValue      = deleteConfigValue
)
