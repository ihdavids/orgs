package cosmere

import (
	"math/rand"
	"strings"
)

// Names in the style of each setting's peoples, our own lists, for a
// character or an NPC rolled with no name given.

var rosharGiven = []string{
	"Abeth", "Adalar", "Ashir", "Balat", "Camar", "Danlan", "Elthan", "Garam", "Hesira", "Ialan", "Jesk", "Kalami", "Lirel", "Malata", "Nazhan", "Palona", "Rokar", "Seveth", "Torol", "Vathan", "Yanash", "Zahrin", "Kenrel", "Teshav", "Davin", "Rysa", "Vstel", "Gavan", "Talik", "Meshal", "Zayah", "Inadara", "Kshana", "Tozbek", "Lhan", "Marai", "Nalan", "Ruthen", "Sedin", "Tavinar",
}

var rosharFamily = []string{
	"Khalan", "Davaren", "Sarrin", "Aladen", "Rutharel", "Thanen", "Vamel", "Roiad", "Hathem", "Bethan", "Sebaren", "Dalan", "Torvan", "Mareth", "Kemal", "Tavan", "Ilanar",
}

var singerNames = []string{
	"Thude", "Varanis", "Demid", "Bila", "Klade", "Gangnah", "Melu", "Hutrem", "Kaz", "Laral", "Rashi", "Abrial", "Esh", "Venas", "Tirn", "Oshar",
}

var scadrialGiven = []string{
	"Kell", "Rena", "Tepper", "Aradan", "Feldi", "Jastes", "Remmin", "Sela", "Tavi", "Lesha", "Dorin", "Hadra", "Mennis", "Ulef", "Theron", "Garret", "Faren", "Brill", "Lestib", "Milen", "Ore", "Shanna", "Wenna", "Corin", "Halden", "Mirabel", "Tobin", "Esk", "Vessa", "Ardel", "Juna", "Pell",
}

var scadrialFamily = []string{
	"Elariel", "Lekalen", "Tekiel", "Renoux", "Erikel", "Penrod", "Hammond", "Delton", "Mallet", "Strand", "Orden", "Shellan", "Hastin", "Venmore", "Daraway", "Colm",
}

// RandomName is a name for a character of a setting and ancestry.
func RandomName(rng *rand.Rand, setting, ancestry string) string {
	pick := func(l []string) string { return l[rng.Intn(len(l))] }
	switch {
	case setting == Mistborn:
		if rng.Intn(3) == 0 {
			return pick(scadrialGiven) + " " + pick(scadrialFamily)
		}
		return pick(scadrialGiven)
	case strings.Contains(strings.ToLower(ancestry), "singer"):
		return pick(singerNames)
	}
	if rng.Intn(3) == 0 {
		return pick(rosharGiven) + " " + pick(rosharFamily)
	}
	return pick(rosharGiven)
}
