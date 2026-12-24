package player

import (
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/nbtkey"
)

// Books and quills as BDS 1.26.60: the BookEdit handler (with text filtering off) takes
// the item in the packet's inventory slot, edits a copy and puts it back in that slot. Each edit only works on
// a book and quill with user data: replace a page, add one (inserting),
// delete one and swap two, each page a compound of "text" and
// "photoname" in the "pages" list, at most 50 pages; signing writes author, xuid, title and generation 0 and turns it into one written book.
// Anything else in the slot becomes nothing, which BDS then does not put back.
//
// BDS takes text of any length, so one client can grow a book by megabytes a page. Helix's own
// rule: an edit whose page text is over bookMaxPageBytes, or whose photo name, title, author or
// XUID is over bookMaxFieldBytes, is ignored. Both are far above what the client's book screen
// lets a player type.
const (
	bookMaxPages      = 50
	bookMaxPageBytes  = 4096
	bookMaxFieldBytes = 256
	bookPageTextTag   = "text"
	bookPagePhotoTag  = "photoname"
	bookAuthorTag     = "author"
	bookTitleTag      = "title"
	bookXUIDTag       = "xuid"
	bookGenerationTag = "generation"
)

// BookEditEvent fires when a player edits or signs a book and quill, before the book in its slot
// changes. Cancelled, the book stays as it was; Book may be changed. Runs: the player's region.
type BookEditEvent struct {
	Cancellable
	Player *Player
	// Slot is the book's inventory slot.
	Slot int
	// Was is the book before the edit, which must not be changed, and Book what the slot will
	// hold: a written book once signed.
	Was, Book ItemStack
	// Signed marks the book signed.
	Signed bool
}

// OnBookEdit listens to players editing and signing books.
func OnBookEdit(s *Setup, fn func(e *BookEditEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.bookEditEv, fn, p, opts...)
}

// handleBookEdit is the client editing or signing the book in one of its inventory slots.
func handleBookEdit(p *Player, pk *packet.BookEdit) {
	inv := &p.inventory
	slot := int(pk.InventorySlot)
	if slot < 0 || slot >= len(inv.main) {
		return
	}
	book := inv.main[slot]
	if book.Name != itemname.WritableBook {
		return
	}
	if !bookEditFits(pk) {
		return
	}
	if _, ok := item.Pages(book.Tag); !ok {
		return
	}
	book.Tag = cloneNBT(item.WithPages(book.Tag))
	switch pk.ActionType {
	case packet.BookActionReplacePage:
		replacePage(book.Tag, int(pk.PageNumber), pk.Text, pk.PhotoName)
	case packet.BookActionAddPage:
		addPage(book.Tag, int(pk.PageNumber), pk.Text, pk.PhotoName)
	case packet.BookActionDeletePage:
		deletePage(book.Tag, int(pk.PageNumber))
	case packet.BookActionSwapPages:
		swapPages(book.Tag, int(pk.PageNumber), int(pk.SecondaryPageNumber))
	case packet.BookActionSign:
		book = p.s.signBook(book, pk)
	default:
		return
	}
	if ev := &p.s.game.bookEditEv; ev.Has() {
		e := BookEditEvent{Player: p, Slot: slot, Was: inv.main[slot], Book: book, Signed: pk.ActionType == packet.BookActionSign}
		ev.fire(&e)
		if e.Cancelled() {
			// Its client shows the edit until it is sent the book as it is.
			p.sendSlot(slot)
			p.flush()
			return
		}
		book = e.Book
	}
	inv.main[slot] = book
	p.sendSlot(slot)
	p.sendEquipment()
	p.flush()
}

// bookEditFits reports whether every string of the edit is within Helix's book limits.
func bookEditFits(pk *packet.BookEdit) bool {
	return len(pk.Text) <= bookMaxPageBytes && len(pk.PhotoName) <= bookMaxFieldBytes &&
		len(pk.Title) <= bookMaxFieldBytes && len(pk.Author) <= bookMaxFieldBytes && len(pk.XUID) <= bookMaxFieldBytes
}

// signBook turns the book and quill into one written book by the packet's author, as BDS:
// the author and title are what the client sent, and it is the original (generation 0).
func (s *Host) signBook(book ItemStack, pk *packet.BookEdit) ItemStack {
	tag := book.Tag
	tag[bookAuthorTag] = pk.Author
	tag[bookXUIDTag] = pk.XUID
	tag[bookTitleTag] = pk.Title
	tag[bookGenerationTag] = int32(0)
	return s.freshStack(ItemStack{Name: itemname.WrittenBook, Count: 1, Tag: tag})
}

// bookPage is one page as BDS saves it.
func bookPage(text, photo string) map[string]any {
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
		list = append(list, bookPage("", ""))
	}
	return append(list, bookPage(text, photo))
}

// replacePage sets the text of page, adding empty pages up to it when it is past the end.
func replacePage(tag map[string]any, page int, text, photo string) {
	if page < 0 || page >= bookMaxPages {
		return
	}
	list := pageList(tag)
	if page >= len(list) {
		tag[nbtkey.Pages] = padPages(list, page, text, photo)
		return
	}
	list[page] = bookPage(text, photo)
	tag[nbtkey.Pages] = list
}

// addPage inserts a page at page, moving the later ones on; a book of 50 pages takes none.
func addPage(tag map[string]any, page int, text, photo string) {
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
	list[page] = bookPage(text, photo)
	tag[nbtkey.Pages] = list
}

// deletePage takes page out, the later ones moving back.
func deletePage(tag map[string]any, page int) {
	list := pageList(tag)
	if page < 0 || page >= len(list) {
		return
	}
	tag[nbtkey.Pages] = append(list[:page:page], list[page+1:]...)
}

// swapPages swaps two pages that are both in the book.
func swapPages(tag map[string]any, a, b int) {
	list := pageList(tag)
	if a < 0 || b < 0 || a >= len(list) || b >= len(list) {
		return
	}
	list[a], list[b] = list[b], list[a]
}
