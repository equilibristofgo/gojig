package beverage

import (
	"reflect"
	"testing"
)

func TestPrepareRecipeCoffeeWithAndWithoutHook(t *testing.T) {
	withCond := PrepareRecipe(&Coffee{WithCondiments: true})
	wantWith := []string{"boil water", "brew coffee grinds", "pour in cup", "add sugar and milk"}
	if !reflect.DeepEqual(withCond, wantWith) {
		t.Fatalf("Coffee(true) = %v, want %v", withCond, wantWith)
	}

	withoutCond := PrepareRecipe(&Coffee{WithCondiments: false})
	wantWithout := []string{"boil water", "brew coffee grinds", "pour in cup"}
	if !reflect.DeepEqual(withoutCond, wantWithout) {
		t.Fatalf("Coffee(false) = %v, want %v", withoutCond, wantWithout)
	}
}

func TestPrepareRecipeTeaWithAndWithoutHook(t *testing.T) {
	withCond := PrepareRecipe(&Tea{WithCondiments: true})
	wantWith := []string{"boil water", "steep tea bag", "pour in cup", "add lemon"}
	if !reflect.DeepEqual(withCond, wantWith) {
		t.Fatalf("Tea(true) = %v, want %v", withCond, wantWith)
	}

	withoutCond := PrepareRecipe(&Tea{WithCondiments: false})
	wantWithout := []string{"boil water", "steep tea bag", "pour in cup"}
	if !reflect.DeepEqual(withoutCond, wantWithout) {
		t.Fatalf("Tea(false) = %v, want %v", withoutCond, wantWithout)
	}
}

