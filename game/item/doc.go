// Package item holds an item stack as a value: its count, tags, name, damage, enchantments and
// adventure lists, what it holds inside (a bundle's or a shulker box's items, a book's pages),
// how it is saved, how clients are sent it, and how items of older versions are read. It knows
// no player, block or world: using an item, windows and dropped items are actor/player's.
//
// API: stable
package item
