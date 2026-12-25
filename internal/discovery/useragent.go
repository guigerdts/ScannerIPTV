package discovery

import "scanneriptv/internal/product"

// Product es el identificador contractual único del producto. Todas las
// peticiones del crawler y de los proveedores deben usar UserAgent().
const Product = product.Name

// UserAgent devuelve el único User-Agent del producto. Sin versión devuelve el
// nombre del producto; con versión, "iptvscan/<versión>". Ningún proveedor debe
// construir este valor por su cuenta (N-03).
func UserAgent(version string) string {
	return product.UserAgent(version)
}
