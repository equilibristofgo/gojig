package hometheater

// Amplifier controls audio output.
type Amplifier struct{ On bool }

func (a *Amplifier) TurnOn() string  { a.On = true; return "amp on" }
func (a *Amplifier) TurnOff() string { a.On = false; return "amp off" }

// Projector controls video projection.
type Projector struct{ Movie string }

func (p *Projector) Play(movie string) string { p.Movie = movie; return "playing " + movie }
func (p *Projector) Stop() string             { p.Movie = ""; return "projector off" }

// TheaterLights controls room lighting.
type TheaterLights struct{ Level int }

func (l *TheaterLights) Dim(level int) string { l.Level = level; return "lights dimmed" }
func (l *TheaterLights) Bright() string       { l.Level = 100; return "lights on" }

// HomeTheaterFacade provides a simplified interface to control the home theater system.
type HomeTheaterFacade struct {
	amp    *Amplifier
	proj   *Projector
	lights *TheaterLights
}

// NewHomeTheaterFacade creates a new instance of HomeTheaterFacade.
func NewHomeTheaterFacade(amp *Amplifier, proj *Projector, lights *TheaterLights) *HomeTheaterFacade {
	return &HomeTheaterFacade{amp: amp, proj: proj, lights: lights}
}

// WatchMovie starts playing a movie in the home theater.
func (htf *HomeTheaterFacade) WatchMovie(movie string) []string {
	return []string{
		(htf.lights).Dim(10),
		(htf.amp).TurnOn(),
		(htf.proj).Play(movie),
	}
}

// EndMovie ends the movie playback and resets the home theater system.
func (htf *HomeTheaterFacade) EndMovie() []string {
	return []string{
		(htf.proj).Stop(),
		(htf.amp).TurnOff(),
		(htf.lights).Bright(),
	}
}
