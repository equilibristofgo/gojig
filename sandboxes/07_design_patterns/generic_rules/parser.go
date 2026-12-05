package gofgeneric

// En un parser.go, hacer switch sobre tok.Kind con >=3 ramas SÍ es válido -> 0 falsos positivos.
type Token struct {
	Kind string
}

func ParseToken(tok *Token) int {
	switch tok.Kind {
	case "IDENT":
		return 1
	case "NUMBER":
		return 2
	case "STRING":
		return 3
	default:
		return 0
	}
}

