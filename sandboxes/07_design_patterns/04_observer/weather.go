package weather

import "fmt"

// Observer interface defines the Update method that observers must implement.
type Observer interface {
	Update(temp, humidity float64)
}

// WeatherStation stores the latest temperature and humidity readings and manages observers.
type WeatherStation struct {
	observers   []Observer
	Temperature float64
	Humidity    float64
}

// Register adds an observer to the WeatherStation's list of observers.
func (w *WeatherStation) Register(o Observer) {
	w.observers = append(w.observers, o)
}

// Remove removes an observer from the WeatherStation's list of observers.
func (w *WeatherStation) Remove(o Observer) {
	for i, observer := range w.observers {
		if observer == o {
			w.observers = append(w.observers[:i], w.observers[i+1:]...)
			break
		}
	}
}

// SetMeasurements updates the weather readings and notifies all registered observers.
func (w *WeatherStation) SetMeasurements(temp, humidity float64) {
	w.Temperature = temp
	w.Humidity = humidity
	for _, observer := range w.observers {
		observer.Update(temp, humidity)
	}
}

// CurrentDisplay displays the current temperature and humidity.
type CurrentDisplay struct {
	Temperature float64
	Humidity    float64
}

// Update implements the Observer interface for CurrentDisplay.
func (d *CurrentDisplay) Update(temp, humidity float64) {
	d.Temperature = temp
	d.Humidity = humidity
	fmt.Printf("Current display: Temp = %f, Humidity = %f\n", d.Temperature, d.Humidity)
}

// MaxTempDisplay displays the maximum temperature recorded and the number of records.
type MaxTempDisplay struct {
	maxTemp      float64
	recordCount  int
	firstReading bool
}

// Update implements the Observer interface for MaxTempDisplay.
func (m *MaxTempDisplay) Update(temp, _ float64) {
	if m.firstReading || temp > m.maxTemp {
		m.maxTemp = temp
		m.recordCount++
		m.firstReading = false
	}
	fmt.Printf("Max temp display: Max Temp = %f, Record Count = %d\n", m.maxTemp, m.recordCount)
}
