package gofgeneric

// En un factory.go, hacer switch sobre cfg.Type con >=3 ramas SÍ es válido -> 0 falsos positivos.
type Spec struct {
	Type string
}

func NewFromSpec(spec *Spec) string {
	switch spec.Type {
	case "postgres":
		return "pg"
	case "sqlite":
		return "lite"
	case "memory":
		return "mem"
	default:
		return "unknown"
	}
}

