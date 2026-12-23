package cli

import (
	"strings"

	"scanneriptv/internal/discovery"
)

// buildVersion es la versión numérica efectiva, única fuente de identificación
// del producto. Los builds oficiales la inyectan con:
//
//	-ldflags "-X scanneriptv/internal/cli.buildVersion=0.4.2"
//
// Sin inyección, el valor de desarrollo es devVersion.
var buildVersion = devVersion

const devVersion = "0.4.2-dev"

// Version devuelve la versión numérica efectiva, sin nombre de producto. La
// usan el comando `version`, el journal/metadatos de ejecución y el User-Agent.
func Version() string {
	v := strings.TrimSpace(buildVersion)
	if v == "" {
		return devVersion
	}
	return v
}

// version devuelve la identificación completa del ejecutable.
func version() string { return discovery.Product + " " + Version() }

// userAgent devuelve el User-Agent contractual con la misma versión efectiva.
func userAgent() string { return discovery.UserAgent(Version()) }
