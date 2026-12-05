package beverage

// BeverageSteps defines the steps required for preparing a beverage.
type BeverageSteps interface {
	Brew() string
	AddCondiments() string
	WantsCondiments() bool
}

// PrepareRecipe is a template method that prepares a beverage based on the given steps.
func PrepareRecipe(b BeverageSteps) []string {
	steps := []string{"boil water", b.Brew(), "pour in cup"}
	if b.WantsCondiments() {
		steps = append(steps, b.AddCondiments())
	}
	return steps
}

// Coffee represents a coffee beverage.
type Coffee struct {
	WithCondiments bool
}

// Brew implements the Brew method for Coffee.
func (c *Coffee) Brew() string {
	return "brew coffee grinds"
}

// AddCondiments implements the AddCondiments method for Coffee.
func (c *Coffee) AddCondiments() string {
	return "add sugar and milk"
}

// WantsCondiments implements the WantsCondiments method for Coffee.
func (c *Coffee) WantsCondiments() bool {
	return c.WithCondiments
}

// Tea represents a tea beverage.
type Tea struct {
	WithCondiments bool
}

// Brew implements the Brew method for Tea.
func (t *Tea) Brew() string {
	return "steep tea bag"
}

// AddCondiments implements the AddCondiments method for Tea.
func (t *Tea) AddCondiments() string {
	return "add lemon"
}

// WantsCondiments implements the WantsCondiments method for Tea.
func (t *Tea) WantsCondiments() bool {
	return t.WithCondiments
}
