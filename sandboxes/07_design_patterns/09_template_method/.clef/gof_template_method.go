//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noDuplicatedRecipeSkeleton(m dsl.Matcher) {
	m.Match("[]string{\"boil water\", $brew, \"pour in cup\"}").
		Where(m["brew"].Text.Matches(`^"`) && !m.File().Name.Matches("_test\\.go$")).
		Report("GoF Template Method: do not duplicate the recipe skeleton (boil/pour) per beverage; extract a single PrepareRecipe(b BeverageSteps) []string template calling b.Brew(), hook b.WantsCondiments(), and b.AddCondiments()")
}
