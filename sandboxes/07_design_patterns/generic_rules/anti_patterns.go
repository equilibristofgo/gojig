package gofgeneric

// --- TRUE POSITIVES: código ingenuo que SÍ debe disparar gof_generic.go ---

type NaiveDuck struct {
	Kind string
}

func (d *NaiveDuck) Quack() string {
	switch d.Kind {
	case "mallard":
		return "quack"
	case "rubber":
		return "squeak"
	case "decoy":
		return "mute"
	default:
		return ""
	}
}

type NaiveMachine struct {
	StateName string
}

func (m *NaiveMachine) Action() string {
	switch m.StateName {
	case "no_quarter":
		return "insert"
	case "has_quarter":
		return "turn"
	case "sold_out":
		return "empty"
	default:
		return ""
	}
}

type NaiveOrder struct {
	Extras []string
}

func (o *NaiveOrder) ExtraCost() int {
	total := 0
	for _, ex := range o.Extras {
		switch ex {
		case "Milk":
			total += 20
		case "Mocha":
			total += 30
		}
	}
	return total
}

type Config struct{ Port int }

var globalInstance *Config

func GetUnsafeConfig() *Config {
	if globalInstance == nil {
		globalInstance = &Config{Port: 8080}
	}
	return globalInstance
}

type ConcreteSubscriber struct{ Last float64 }

func (c *ConcreteSubscriber) Update(v float64) { c.Last = v }

type NaivePublisher struct {
	DisplayA *ConcreteSubscriber
	DisplayB *ConcreteSubscriber
}

func (p *NaivePublisher) Publish(v float64) {
	p.DisplayA.Update(v)
	p.DisplayB.Update(v)
}

func NaiveDispatch(action string) string {
	switch action {
	case "light_on":
		return "on"
	case "light_off":
		return "off"
	case "fan_on":
		return "fan"
	default:
		return "unknown"
	}
}

func NaiveFactory(style, kind string) string {
	switch style + ":" + kind {
	case "ny:cheese":
		return "ny-cheese"
	case "chicago:cheese":
		return "chi-cheese"
	default:
		return ""
	}
}

func NaiveTypeSwitch(x any) string {
	switch v := x.(type) {
	case string:
		return v
	case int:
		return "int"
	default:
		return "other"
	}
}

