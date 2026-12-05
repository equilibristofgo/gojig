package hometheater

import (
	"reflect"
	"testing"
)

func TestHomeTheaterFacadeWatchAndEndMovie(t *testing.T) {
	amp := &Amplifier{}
	proj := &Projector{}
	lights := &TheaterLights{Level: 100}

	facade := NewHomeTheaterFacade(amp, proj, lights)

	watchSteps := facade.WatchMovie("Matrix")
	wantWatch := []string{"lights dimmed", "amp on", "playing Matrix"}
	if !reflect.DeepEqual(watchSteps, wantWatch) {
		t.Fatalf("WatchMovie() = %v, want %v", watchSteps, wantWatch)
	}
	if !amp.On || proj.Movie != "Matrix" || lights.Level != 10 {
		t.Fatalf("unexpected subsystem state after WatchMovie: amp=%+v proj=%+v lights=%+v", amp, proj, lights)
	}

	endSteps := facade.EndMovie()
	wantEnd := []string{"projector off", "amp off", "lights on"}
	if !reflect.DeepEqual(endSteps, wantEnd) {
		t.Fatalf("EndMovie() = %v, want %v", endSteps, wantEnd)
	}
	if amp.On || proj.Movie != "" || lights.Level != 100 {
		t.Fatalf("unexpected subsystem state after EndMovie: amp=%+v proj=%+v lights=%+v", amp, proj, lights)
	}
}

