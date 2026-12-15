package sepaxml

import (
	"strings"
	"unicode/utf8"
)

// Sanitizer controls transformation of SEPA text (PHP: StringHelper).
// Its zero value uses DefaultSanitizer.
type Sanitizer struct {
	fn       func(string) string
	disabled bool
}

// DefaultSanitizer transliterates European Latin letters to the EPC basic character set.
func DefaultSanitizer() Sanitizer { return Sanitizer{} }

// DisabledSanitizer preserves caller text. File rendering still applies XML escaping.
func DisabledSanitizer() Sanitizer { return Sanitizer{disabled: true} }

// CustomSanitizer applies fn to each sanitizable field. A nil fn restores the default.
// A callback shared by concurrent documents must be safe for concurrent calls.
// Callbacks run while the file or builder lock is held and must not re-enter the same instance.
func CustomSanitizer(fn func(string) string) Sanitizer { return Sanitizer{fn: fn} }

// Sanitize transforms text. For example, DefaultSanitizer().Sanitize("Café") returns "Cafe".
// File rendering independently validates both the input and the result.
func (s Sanitizer) Sanitize(value string) string {
	if s.disabled {
		return value
	}
	if s.fn != nil {
		return s.fn(value)
	}
	var out strings.Builder
	out.Grow(len(value))
	for _, r := range value {
		if basicLatin(r) {
			out.WriteByte(byte(r))
			continue
		}
		out.WriteString(transliterate(r))
	}
	return out.String()
}

func basicLatin(r rune) bool {
	return r <= 127 && (asciiLetter(byte(r)) || asciiDigit(byte(r)) || strings.ContainsRune("/-?:().,'+ ", r))
}

func transliterate(r rune) string {
	switch r {
	case 'Ä':
		return "Ae"
	case 'ä':
		return "ae"
	case 'Ö', 'Ø':
		return "Oe"
	case 'ö', 'ø':
		return "oe"
	case 'Ü':
		return "Ue"
	case 'ü':
		return "ue"
	case 'ß':
		return "ss"
	case 'ẞ':
		return "SS"
	case 'Æ', 'Ǽ', 'Ǣ':
		return "AE"
	case 'æ', 'ǽ', 'ǣ':
		return "ae"
	case 'Œ':
		return "OE"
	case 'œ':
		return "oe"
	case 'Ĳ':
		return "IJ"
	case 'ĳ':
		return "ij"
	case 'Þ':
		return "Th"
	case 'þ':
		return "th"
	case 'Ð', 'Đ':
		return "D"
	case 'ð', 'đ':
		return "d"
	case 'Ħ':
		return "H"
	case 'ħ':
		return "h"
	case 'ı':
		return "i"
	case 'Ł':
		return "L"
	case 'ł':
		return "l"
	case 'Ŋ':
		return "N"
	case 'ŋ':
		return "n"
	case 'Ŧ':
		return "T"
	case 'ŧ':
		return "t"
	case 'ſ':
		return "s"
	}
	return decomposedLatin(r)
}

func checkInputString(value, field string, maxBytes int) *Error {
	if len(value) > maxBytes {
		return problem(ErrLimitExceeded, field, "field exceeds the byte limit")
	}
	if !utf8.ValidString(value) {
		return problem(ErrInvalidEncoding, field, "field must be UTF-8")
	}
	return nil
}

func checkString(value, field string, maxBytes int) *Error {
	if err := checkInputString(value, field, maxBytes); err != nil {
		return err
	}
	for _, r := range value {
		if !xmlRune(r) {
			return problem(ErrInvalidXMLCharacter, field, "field contains a character forbidden by XML 1.0")
		}
	}
	return nil
}

func xmlRune(r rune) bool {
	return r == '\t' || r == '\n' || r == '\r' || r >= 0x20 && r <= 0xd7ff ||
		r >= 0xe000 && r <= 0xfffd || r >= 0x10000 && r <= 0x10ffff
}

// Canonical Unicode decompositions of precomposed letters in Latin-1,
// Latin Extended-A/B, and Latin Extended Additional.
func decomposedLatin(r rune) string {
	switch r {
	case 'À', 'Á', 'Â', 'Ã', 'Å', 'Ā', 'Ă', 'Ą', 'Ǎ', 'Ǟ', 'Ǡ', 'Ǻ', 'Ȁ', 'Ȃ', 'Ȧ', 'Ḁ', 'Ạ', 'Ả', 'Ấ', 'Ầ', 'Ẩ', 'Ẫ', 'Ậ', 'Ắ', 'Ằ', 'Ẳ', 'Ẵ', 'Ặ':
		return "A"
	case 'Ḃ', 'Ḅ', 'Ḇ':
		return "B"
	case 'Ç', 'Ć', 'Ĉ', 'Ċ', 'Č', 'Ḉ':
		return "C"
	case 'Ď', 'Ḋ', 'Ḍ', 'Ḏ', 'Ḑ', 'Ḓ':
		return "D"
	case 'È', 'É', 'Ê', 'Ë', 'Ē', 'Ĕ', 'Ė', 'Ę', 'Ě', 'Ȅ', 'Ȇ', 'Ȩ', 'Ḕ', 'Ḗ', 'Ḙ', 'Ḛ', 'Ḝ', 'Ẹ', 'Ẻ', 'Ẽ', 'Ế', 'Ề', 'Ể', 'Ễ', 'Ệ':
		return "E"
	case 'Ḟ':
		return "F"
	case 'Ĝ', 'Ğ', 'Ġ', 'Ģ', 'Ǧ', 'Ǵ', 'Ḡ':
		return "G"
	case 'Ĥ', 'Ȟ', 'Ḣ', 'Ḥ', 'Ḧ', 'Ḩ', 'Ḫ':
		return "H"
	case 'Ì', 'Í', 'Î', 'Ï', 'Ĩ', 'Ī', 'Ĭ', 'Į', 'İ', 'Ǐ', 'Ȉ', 'Ȋ', 'Ḭ', 'Ḯ', 'Ỉ', 'Ị':
		return "I"
	case 'Ĵ':
		return "J"
	case 'Ķ', 'Ǩ', 'Ḱ', 'Ḳ', 'Ḵ':
		return "K"
	case 'Ĺ', 'Ļ', 'Ľ', 'Ḷ', 'Ḹ', 'Ḻ', 'Ḽ':
		return "L"
	case 'Ḿ', 'Ṁ', 'Ṃ':
		return "M"
	case 'Ñ', 'Ń', 'Ņ', 'Ň', 'Ǹ', 'Ṅ', 'Ṇ', 'Ṉ', 'Ṋ':
		return "N"
	case 'Ò', 'Ó', 'Ô', 'Õ', 'Ō', 'Ŏ', 'Ő', 'Ơ', 'Ǒ', 'Ǫ', 'Ǭ', 'Ȍ', 'Ȏ', 'Ȫ', 'Ȭ', 'Ȯ', 'Ȱ', 'Ṍ', 'Ṏ', 'Ṑ', 'Ṓ', 'Ọ', 'Ỏ', 'Ố', 'Ồ', 'Ổ', 'Ỗ', 'Ộ', 'Ớ', 'Ờ', 'Ở', 'Ỡ', 'Ợ':
		return "O"
	case 'Ṕ', 'Ṗ':
		return "P"
	case 'Ŕ', 'Ŗ', 'Ř', 'Ȑ', 'Ȓ', 'Ṙ', 'Ṛ', 'Ṝ', 'Ṟ':
		return "R"
	case 'Ś', 'Ŝ', 'Ş', 'Š', 'Ș', 'Ṡ', 'Ṣ', 'Ṥ', 'Ṧ', 'Ṩ':
		return "S"
	case 'Ţ', 'Ť', 'Ț', 'Ṫ', 'Ṭ', 'Ṯ', 'Ṱ':
		return "T"
	case 'Ù', 'Ú', 'Û', 'Ũ', 'Ū', 'Ŭ', 'Ů', 'Ű', 'Ų', 'Ư', 'Ǔ', 'Ǖ', 'Ǘ', 'Ǚ', 'Ǜ', 'Ȕ', 'Ȗ', 'Ṳ', 'Ṵ', 'Ṷ', 'Ṹ', 'Ṻ', 'Ụ', 'Ủ', 'Ứ', 'Ừ', 'Ử', 'Ữ', 'Ự':
		return "U"
	case 'Ṽ', 'Ṿ':
		return "V"
	case 'Ŵ', 'Ẁ', 'Ẃ', 'Ẅ', 'Ẇ', 'Ẉ':
		return "W"
	case 'Ẋ', 'Ẍ':
		return "X"
	case 'Ý', 'Ŷ', 'Ÿ', 'Ȳ', 'Ẏ', 'Ỳ', 'Ỵ', 'Ỷ', 'Ỹ':
		return "Y"
	case 'Ź', 'Ż', 'Ž', 'Ẑ', 'Ẓ', 'Ẕ':
		return "Z"
	case 'à', 'á', 'â', 'ã', 'å', 'ā', 'ă', 'ą', 'ǎ', 'ǟ', 'ǡ', 'ǻ', 'ȁ', 'ȃ', 'ȧ', 'ḁ', 'ạ', 'ả', 'ấ', 'ầ', 'ẩ', 'ẫ', 'ậ', 'ắ', 'ằ', 'ẳ', 'ẵ', 'ặ':
		return "a"
	case 'ḃ', 'ḅ', 'ḇ':
		return "b"
	case 'ç', 'ć', 'ĉ', 'ċ', 'č', 'ḉ':
		return "c"
	case 'ď', 'ḋ', 'ḍ', 'ḏ', 'ḑ', 'ḓ':
		return "d"
	case 'è', 'é', 'ê', 'ë', 'ē', 'ĕ', 'ė', 'ę', 'ě', 'ȅ', 'ȇ', 'ȩ', 'ḕ', 'ḗ', 'ḙ', 'ḛ', 'ḝ', 'ẹ', 'ẻ', 'ẽ', 'ế', 'ề', 'ể', 'ễ', 'ệ':
		return "e"
	case 'ḟ':
		return "f"
	case 'ĝ', 'ğ', 'ġ', 'ģ', 'ǧ', 'ǵ', 'ḡ':
		return "g"
	case 'ĥ', 'ȟ', 'ḣ', 'ḥ', 'ḧ', 'ḩ', 'ḫ', 'ẖ':
		return "h"
	case 'ì', 'í', 'î', 'ï', 'ĩ', 'ī', 'ĭ', 'į', 'ǐ', 'ȉ', 'ȋ', 'ḭ', 'ḯ', 'ỉ', 'ị':
		return "i"
	case 'ĵ', 'ǰ':
		return "j"
	case 'ķ', 'ǩ', 'ḱ', 'ḳ', 'ḵ':
		return "k"
	case 'ĺ', 'ļ', 'ľ', 'ḷ', 'ḹ', 'ḻ', 'ḽ':
		return "l"
	case 'ḿ', 'ṁ', 'ṃ':
		return "m"
	case 'ñ', 'ń', 'ņ', 'ň', 'ǹ', 'ṅ', 'ṇ', 'ṉ', 'ṋ':
		return "n"
	case 'ò', 'ó', 'ô', 'õ', 'ō', 'ŏ', 'ő', 'ơ', 'ǒ', 'ǫ', 'ǭ', 'ȍ', 'ȏ', 'ȫ', 'ȭ', 'ȯ', 'ȱ', 'ṍ', 'ṏ', 'ṑ', 'ṓ', 'ọ', 'ỏ', 'ố', 'ồ', 'ổ', 'ỗ', 'ộ', 'ớ', 'ờ', 'ở', 'ỡ', 'ợ':
		return "o"
	case 'ṕ', 'ṗ':
		return "p"
	case 'ŕ', 'ŗ', 'ř', 'ȑ', 'ȓ', 'ṙ', 'ṛ', 'ṝ', 'ṟ':
		return "r"
	case 'ś', 'ŝ', 'ş', 'š', 'ș', 'ṡ', 'ṣ', 'ṥ', 'ṧ', 'ṩ':
		return "s"
	case 'ţ', 'ť', 'ț', 'ṫ', 'ṭ', 'ṯ', 'ṱ', 'ẗ':
		return "t"
	case 'ù', 'ú', 'û', 'ũ', 'ū', 'ŭ', 'ů', 'ű', 'ų', 'ư', 'ǔ', 'ǖ', 'ǘ', 'ǚ', 'ǜ', 'ȕ', 'ȗ', 'ṳ', 'ṵ', 'ṷ', 'ṹ', 'ṻ', 'ụ', 'ủ', 'ứ', 'ừ', 'ử', 'ữ', 'ự':
		return "u"
	case 'ṽ', 'ṿ':
		return "v"
	case 'ŵ', 'ẁ', 'ẃ', 'ẅ', 'ẇ', 'ẉ', 'ẘ':
		return "w"
	case 'ẋ', 'ẍ':
		return "x"
	case 'ý', 'ÿ', 'ŷ', 'ȳ', 'ẏ', 'ẙ', 'ỳ', 'ỵ', 'ỷ', 'ỹ':
		return "y"
	case 'ź', 'ż', 'ž', 'ẑ', 'ẓ', 'ẕ':
		return "z"
	default:
		return " "
	}
}
