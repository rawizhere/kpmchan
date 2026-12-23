package board

import (
	"slices"
	"strings"
	"unicode"
)

// IconFallback is the fallback emoji attached to every sticker in the Telegram pack.
const IconFallback = "🎵"

// Icon is an optional group emblem a visitor can attach to a post.
type Icon struct {
	Slug    string
	Label   string
	EmojiID string
}

// Path returns the static URL of the icon.
func (i Icon) Path() string { return "/static/icons/" + i.Slug + ".png" }

// Icons lists the group emblems available on /static/icons/<slug>.png.
var Icons = []Icon{
	{"a2olite", "A2O Lite", "5287290271078331175"},
	{"aespa", "aespa", "5287745241258962608"},
	{"artms", "ARTMS", "5287783762820642687"},
	{"atheart", "AtHeart", "5287762897869520275"},
	{"babydontcry", "Baby DONT Cry", "5287494462413516311"},
	{"babymonster", "BabyMonster", "5287766887894135710"},
	{"badvillain", "BadVillain", "5287783191589991460"},
	{"cosmosy", "cosmosy", "5287457856407254008"},
	{"fromis9", "fromis_9", "5287729190966179096"},
	{"hearts2hearts", "Hearts2Hearts", "5287529818584299402"},
	{"heartofwoman", "Heart of Woman", "5287551134506989103"},
	{"hitgs", "HITGS", "5287476183032705056"},
	{"idle", "i-dle", "5287371939881465237"},
	{"ifeye", "ifeye", "5287307541141828065"},
	{"illit", "ILLIT", "5287639237171134597"},
	{"ive", "IVE", "5287481190964574300"},
	{"izna", "izna", "5287432120963213181"},
	{"kiiikiii", "KiiiKiii", "5287698636568894901"},
	{"kiiras", "Kiiras", "5287692537715274269"},
	{"kissoflife", "Kiss of Life", "5287594749899877943"},
	{"lesserafim", "LE SSERAFIM", "5289998497066562178"},
	{"madein", "Madein", "5287724410667578306"},
	{"meovv", "Meovv", "5287631879892151412"},
	{"newjeans", "NewJeans", "5287581654544594990"},
	{"nmixx", "NMIXX", "5287765930116428844"},
	{"oddyouth", "Odd Youth", "5287469341149803008"},
	{"qwer", "QWER", "5287486727177418834"},
	{"redvelvet", "Red Velvet", "5287352745672623094"},
	{"rescene", "Rescene", "5287392401105662062"},
	{"saymyname", "Say My Name", "5287738197512596032"},
	{"stayc", "STAYC", "5287777646787212715"},
	{"triples", "tripleS", "5287668713531682796"},
	{"tuide", "TUIDE", "5287494874730375871"},
	{"twice", "Twice", "5287398929455955136"},
	{"unchild", "UNCHILD", "5287515408969019678"},
	{"uspeer", "USPEER", "5287376634280720887"},
	{"vvup", "VVUP", "5287458595141628430"},
	{"youngposse", "Young Posse", "5287295437923991865"},
}

// FindIcon looks up a group icon by slug.
func FindIcon(slug string) (Icon, bool) {
	i := slices.IndexFunc(Icons, func(ic Icon) bool { return ic.Slug == slug })
	if i < 0 {
		return Icon{}, false
	}
	return Icons[i], true
}

// FindIconByEmojiID looks up a group icon by its Telegram custom emoji id.
func FindIconByEmojiID(id string) (Icon, bool) {
	if id == "" {
		return Icon{}, false
	}
	i := slices.IndexFunc(Icons, func(ic Icon) bool { return ic.EmojiID == id })
	if i < 0 {
		return Icon{}, false
	}
	return Icons[i], true
}

// MatchIcon matches a slug or display name ignoring case, spaces and punctuation.
func MatchIcon(query string) (Icon, bool) {
	key := iconKey(query)
	if key == "" {
		return Icon{}, false
	}
	i := slices.IndexFunc(Icons, func(ic Icon) bool {
		return ic.Slug == key || iconKey(ic.Label) == key
	})
	if i < 0 {
		return Icon{}, false
	}
	return Icons[i], true
}

func iconKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// CheckIcon accepts an empty slug or a known icon slug.
func CheckIcon(slug string) error {
	if slug == "" {
		return nil
	}
	if _, ok := FindIcon(slug); !ok {
		return Invalid("Нет такой иконки.")
	}
	return nil
}
