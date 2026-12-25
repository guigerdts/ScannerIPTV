// Package product define el identificador contractual único del producto y su
// User-Agent. Vive en un paquete de bajo nivel para que transporte, proveedores
// y CLI compartan la misma fuente sin duplicar literales ni versiones.
package product

import "strings"

// Name es el identificador contractual del producto.
const Name = "iptvscan"

// UserAgent devuelve "iptvscan" sin versión o "iptvscan/<versión>" si la hay.
func UserAgent(version string) string {
	version = strings.TrimSpace(version)
	if version == "" {
		return Name
	}
	return Name + "/" + version
}
