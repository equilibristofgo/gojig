package gofgeneric

import (
	"strings"
	"sync"
)

// --- TRUE NEGATIVES: código válido que NO debe disparar falsos positivos ---

type SimpleToggle struct {
	Mode string
}

// Solo 2 casos: NO debe disparar (umbral es >=3 casos).
func (s *SimpleToggle) Label() string {
	switch s.Mode {
	case "dark":
		return "Dark"
	case "light":
		return "Light"
	}
	return "Auto"
}

// Bucle normal sobre []string sin switch: NO debe disparar.
func JoinTags(tags []string) string {
	var b strings.Builder
	for _, t := range tags {
		b.WriteString(t)
	}
	return b.String()
}

// Singleton seguro con sync.Once: NO debe disparar.
var (
	safeOnce     sync.Once
	safeInstance *Config
)

func GetSafeConfig() *Config {
	safeOnce.Do(func() {
		safeInstance = &Config{Port: 8080}
	})
	return safeInstance
}

