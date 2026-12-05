package gofgeneric

// En un cli.go, despachar subcomandos por string SÍ es válido -> 0 falsos positivos.
func RunCLI(cmd string) string {
	switch cmd {
	case "init":
		return "init"
	case "build":
		return "build"
	case "test":
		return "test"
	default:
		return "help"
	}
}

