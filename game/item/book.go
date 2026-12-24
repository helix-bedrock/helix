package item

import (
	"github.com/helix-bedrock/world/nbtkey"
)

// What a book saves, and its limits.
const (
	// bookMaxPages is the most pages a book holds.
	bookMaxPages = 50
	// bookPageTextTag is a page's text.
	bookPageTextTag = "text"
	// bookPagePhotoTag names a page's photo (Education Edition), empty for none.
	bookPagePhotoTag = "photoname"
	// BookAuthorTag is the name of the player who signed a written book.
	BookAuthorTag = "author"
	// BookTitleTag is a written book's title.
	BookTitleTag = "title"
	// BookXUIDTag is the XUID of the player who signed a written book.
	BookXUIDTag = "xuid"
	// BookGenerationTag is how many copies away from the original a written book is, 0 the original.
	BookGenerationTag = "generation"
	// BookMaxGeneration is the generation of a written book that can no longer be copied.
	BookMaxGeneration = 2
)

// BookPage is one page as BDS saves it.
func BookPage(text, photo string) map[string]any {
	return map[string]any{bookPageTextTag: text, bookPagePhotoTag: photo}
}

// pageList is the book's pages, made empty if there were none.
func pageList(tag map[string]any) []any {
	list, _ := tag[nbtkey.Pages].([]any)
	return list
}

// padPages fills the book with empty pages up to page, then adds the page: what BDS does
// when an edit names a page past the end.
func padPages(list []any, page int, text, photo string) []any {
	for len(list) < page {
		list = append(list, BookPage("", ""))
	}
	return append(list, BookPage(text, photo))
}

// ReplacePage sets the text of page, adding empty pages up to it when it is past the end.
func ReplacePage(tag map[string]any, page int, text, photo string) {
	if page < 0 || page >= bookMaxPages {
		return
	}
	list := pageList(tag)
	if page >= len(list) {
		tag[nbtkey.Pages] = padPages(list, page, text, photo)
		return
	}
	list[page] = BookPage(text, photo)
	tag[nbtkey.Pages] = list
}

// AddPage inserts a page at page, moving the later ones on; a book of 50 pages takes none.
func AddPage(tag map[string]any, page int, text, photo string) {
	if page < 0 || page >= bookMaxPages {
		return
	}
	list := pageList(tag)
	if len(list) >= bookMaxPages {
		return
	}
	if page >= len(list) {
		tag[nbtkey.Pages] = padPages(list, page, text, photo)
		return
	}
	list = append(list, nil)
	copy(list[page+1:], list[page:])
	list[page] = BookPage(text, photo)
	tag[nbtkey.Pages] = list
}

// DeletePage takes page out, the later ones moving back.
func DeletePage(tag map[string]any, page int) {
	list := pageList(tag)
	if page < 0 || page >= len(list) {
		return
	}
	tag[nbtkey.Pages] = append(list[:page:page], list[page+1:]...)
}

// SwapPages swaps two pages that are both in the book.
func SwapPages(tag map[string]any, a, b int) {
	list := pageList(tag)
	if a < 0 || b < 0 || a >= len(list) || b >= len(list) {
		return
	}
	list[a], list[b] = list[b], list[a]
}
