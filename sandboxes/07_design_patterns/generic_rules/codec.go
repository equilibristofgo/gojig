package gofgeneric

// En un codec.go, hacer type-switch sobre any para serializar SÍ es válido -> 0 falsos positivos.
func EncodeValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return "num"
	default:
		return "null"
	}
}

