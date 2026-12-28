package player

import (
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/protocol/packet"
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
	bookMaxPageBytes  = 4096
	bookMaxFieldBytes = 256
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
	book.Tag = item.CloneTag(item.WithPages(book.Tag))
	switch pk.ActionType {
	case packet.BookActionReplacePage:
		item.ReplacePage(book.Tag, int(pk.PageNumber), pk.Text, pk.PhotoName)
	case packet.BookActionAddPage:
		item.AddPage(book.Tag, int(pk.PageNumber), pk.Text, pk.PhotoName)
	case packet.BookActionDeletePage:
		item.DeletePage(book.Tag, int(pk.PageNumber))
	case packet.BookActionSwapPages:
		item.SwapPages(book.Tag, int(pk.PageNumber), int(pk.SecondaryPageNumber))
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
	tag[item.BookAuthorTag] = pk.Author
	tag[item.BookXUIDTag] = pk.XUID
	tag[item.BookTitleTag] = pk.Title
	tag[item.BookGenerationTag] = int32(0)
	return s.freshStack(ItemStack{Name: itemname.WrittenBook, Count: 1, Tag: tag})
}
