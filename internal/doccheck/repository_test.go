package doccheck

import "testing"

// SPEC 4.7 T71: реальные README, каталоги, справка и man-страницы синхронны.
func TestRepositoryTranslations(t *testing.T) {
	if err := Check("../.."); err != nil {
		t.Fatal(err)
	}
}
