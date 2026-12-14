package mailrules

import (
	"errors"
	"fmt"
	"strings"

	"serverpanel/internal/siterules"
)

// BlockKind is what a spam filter's block refuses.
type BlockKind string

const (
	BlockAddress BlockKind = "address"
	BlockDomain  BlockKind = "domain"
	BlockWord    BlockKind = "word"
	BlockSize    BlockKind = "size"
)

// BlockKinds are the kinds in the order of the choice on Spam filters.
var BlockKinds = []BlockKind{BlockAddress, BlockDomain, BlockWord, BlockSize}

// Block is one block of a domain. The value of a size block is its kilobytes in digits.
type Block struct {
	Kind  BlockKind
	Value string
}

const (
	minWordBytes = 2
	maxWordBytes = 40
	// A word holds nothing that means something in a pattern, so the root service joins the
	// words into one pattern as they are.
	wordCharacters = lowerCaseLetters + digits + "-"
	wordSeparator  = " "
)

// AdultWords are what the adult filter blocks, each matched as a whole word with capitals
// ignored. Each passes the word rule.
var AdultWords = []string{
	"xxx", "porn", "porno", "pornography", "pornographic", "sexcam", "erotic", "erotica",
	"nude", "nudes", "naked pics", "nsfw", "milf", "horny", "camgirl", "camgirls", "webcam sex",
	"sex chat", "sex video", "sex videos", "sex tape", "adult dating", "hookup", "hookups",
	"escort service", "escort girls", "sexting", "strip show", "live sex", "hot singles",
}

var (
	errNoBlockKind      = errors.New("Choose what to block.")
	errNoBlockedAddress = errors.New("Give an address such as name@example.com, whose part before @ holds only letters, digits and . _ + - =.")
	errNoBlockedDomain  = errors.New("Give a name such as example.com: two or more parts joined by dots, each of lower-case letters, digits and hyphens.")
	errNoBlockedWord    = fmt.Errorf("Give %d to %d lower-case letters, digits and hyphens, with single spaces between words.", minWordBytes, maxWordBytes)
	errNoSizeBlock      = fmt.Errorf("Give a whole number of kilobytes from 1 to %d.", MaxMessageKB)
	errBlockedAlready   = errors.New("This is blocked already.")
	errSecondSizeBlock  = errors.New("This domain has a size block already. Delete it first.")
)

// TypedBlock makes the capitals of a typed block small and checks it by the rule of its kind.
func TypedBlock(kind BlockKind, typed string) (Block, error) {
	block := Block{Kind: kind, Value: lowerASCII(typed)}
	if err := CheckBlock(block); err != nil {
		return Block{}, err
	}
	return block, nil
}

// CheckBlock is the rule of a block of any kind.
func CheckBlock(block Block) error {
	switch block.Kind {
	case BlockAddress:
		return CheckBlockedAddress(block.Value)
	case BlockDomain:
		return CheckBlockedDomain(block.Value)
	case BlockWord:
		return CheckBlockedWord(block.Value)
	case BlockSize:
		kilobytes, isNumber := wholeNumber(block.Value)
		if !isNumber {
			return errNoSizeBlock
		}
		return CheckSizeBlock(kilobytes)
	}
	return errNoBlockKind
}

// CheckBlockedAddress is the rule of a blocked address: an outside address in small letters only.
func CheckBlockedAddress(address string) error {
	if CheckOutsideAddress(address) != nil || address != lowerASCII(address) {
		return errNoBlockedAddress
	}
	return nil
}

// CheckBlockedDomain is the rule of a blocked domain: the panel's hostname rule.
func CheckBlockedDomain(domain string) error {
	if !siterules.IsHostname(domain) {
		return errNoBlockedDomain
	}
	return nil
}

// CheckBlockedWord is the rule of a word block: 2 to 40 bytes of a-z, 0-9 and "-", with single
// spaces between words.
func CheckBlockedWord(word string) error {
	if len(word) < minWordBytes || len(word) > maxWordBytes {
		return errNoBlockedWord
	}
	for _, part := range strings.Split(word, wordSeparator) {
		if part == "" || !hasOnly(part, wordCharacters) {
			return errNoBlockedWord
		}
	}
	return nil
}

// CheckSizeBlock is the rule of a size block: 1 to 51200 kilobytes, the largest message the
// server takes.
func CheckSizeBlock(kilobytes int) error {
	if kilobytes < 1 || kilobytes > MaxMessageKB {
		return errNoSizeBlock
	}
	return nil
}

// CheckNewBlock says whether a block that passed its rule may join a domain's blocks: no block
// twice, and at most one size block.
func CheckNewBlock(existing []Block, added Block) error {
	for _, block := range existing {
		if block == added {
			return errBlockedAlready
		}
		if block.Kind == BlockSize && added.Kind == BlockSize {
			return errSecondSizeBlock
		}
	}
	return nil
}
