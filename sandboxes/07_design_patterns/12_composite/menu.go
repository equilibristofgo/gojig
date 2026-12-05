package menutree

// MenuItem is a leaf dish with a name and price in cents.
type MenuItem struct {
	Title string
	Price int
}

// MenuComponent defines the interface for components in the composite pattern.
type MenuComponent interface {
	Name() string
	TotalPrice() int
	ListNames() []string
}

// Menu represents a composite node that can contain other MenuComponents.
type Menu struct {
	title      string
	components []MenuComponent
}

// NewMenu creates a new Menu with the given title.
func NewMenu(title string) *Menu {
	return &Menu{
		title:      title,
		components: make([]MenuComponent, 0),
	}
}

// Add adds a component to the menu.
func (m *Menu) Add(c MenuComponent) {
	m.components = append(m.components, c)
}

// Name returns the title of the menu.
func (m *Menu) Name() string {
	return m.title
}

// TotalPrice calculates the total price of all components in the menu.
func (m *Menu) TotalPrice() int {
	total := 0
	for _, c := range m.components {
		total += c.TotalPrice()
	}
	return total
}

// ListNames lists the names of all components in the menu.
func (m *Menu) ListNames() []string {
	names := []string{m.title}
	for _, c := range m.components {
		names = append(names, c.ListNames()...)
	}
	return names
}

// Implement MenuComponent methods for MenuItem
func (mi *MenuItem) Name() string {
	return mi.Title
}

func (mi *MenuItem) TotalPrice() int {
	return mi.Price
}

func (mi *MenuItem) ListNames() []string {
	return []string{mi.Title}
}
