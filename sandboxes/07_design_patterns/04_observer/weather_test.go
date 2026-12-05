package weather

import "testing"

func TestWeatherStationObserverPattern(t *testing.T) {
	ws := &WeatherStation{}
	curr := &CurrentDisplay{}
	maxD := &MaxTempDisplay{}

	ws.Register(curr)
	ws.Register(maxD)

	ws.SetMeasurements(20.0, 60.0)
	if curr.Temperature != 20.0 || curr.Humidity != 60.0 {
		t.Fatalf("curr = %+v, want temp=20 humidity=60", curr)
	}
	if maxD.maxTemp != 20.0 || maxD.recordCount != 1 {
		t.Fatalf("maxD = %+v, want MaxTemp=20 RecordCount=1", maxD)
	}

	// Same temperature: should NOT count as a new record (kills > vs >= mutant!)
	ws.SetMeasurements(20.0, 55.0)
	if maxD.maxTemp != 20.0 || maxD.recordCount != 1 {
		t.Fatalf("same temp should not increment RecordCount: %+v", maxD)
	}

	// Higher temperature: new record
	ws.SetMeasurements(28.5, 50.0)
	if curr.Temperature != 28.5 || maxD.maxTemp != 28.5 || maxD.recordCount != 2 {
		t.Fatalf("after 28.5: curr=%+v maxD=%+v", curr, maxD)
	}

	// Lower temperature: max unchanged
	ws.SetMeasurements(15.0, 70.0)
	if curr.Temperature != 15.0 || maxD.maxTemp != 28.5 || maxD.recordCount != 2 {
		t.Fatalf("after 15.0: curr=%+v maxD=%+v", curr, maxD)
	}

	// Unregister maxD and verify it stops receiving updates
	ws.Remove(maxD)
	ws.SetMeasurements(35.0, 40.0)
	if curr.Temperature != 35.0 {
		t.Fatalf("curr should still receive updates: %+v", curr)
	}
	if maxD.maxTemp != 28.5 {
		t.Fatalf("removed observer should not update: %+v", maxD)
	}
}
