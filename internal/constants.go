package internal

import "path"

const (
	IfcFolder       = ".ifc"
	IfcConfigFile   = "ifc.yaml"
	IfcManifestFile = "manifest.json"

	DefaultAPIHost     = "ifc7.dev"
	DeviceFlowClientId = "4ul2l9rbkt7p9g13ho2cnf0pgf"
	DeviceFlowURL      = "https://device-auth.ifc7.dev"
	CognitoDomain      = "https://ifc7-device-auth.auth.us-east-1.amazoncognito.com"
)

var (
	IfcManifestPath = path.Join(IfcFolder, IfcManifestFile)
)

// JSONSchemaVersion is the version of the shape of ifc's JSON output, shown by
// `ifc version --json`. It goes up only when a field is removed or changes
// meaning; adding a field does not change it.
const JSONSchemaVersion = 1

var (
	BuildVersion = "dev"
	GitCommit    = "none"
	BuildTime    = "unknown"
)
