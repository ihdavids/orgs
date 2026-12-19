package randgen

// The tables behind taverns with people in them (tavern.go). All our own;
// tavernAdjectives, tavernNouns and tavernPlaces are the plain tavern
// generator's, in tables.go.

// Words a theme lends a tavern's name and kitchen.
var tavernThemeWords = map[string]struct{ adjs, nouns, dishes []string }{
	"harbour":    {[]string{"drowned", "salty", "tarred", "barnacled"}, []string{"gull", "kraken", "net", "lobster", "harpoon"}, []string{"Eel pie with a crust like a lid", "Fisherman's stew, whatever came in", "Smoked herring on black bread"}},
	"court":      {[]string{"gilded", "velvet", "perfumed", "courtly"}, []string{"peacock", "swan", "coronet", "fan"}, []string{"Larks' tongues in aspic", "Swan pie, very small portions", "Sugared violets and white wine syllabub"}},
	"temple":     {[]string{"pious", "blessed", "humble", "hallowed"}, []string{"bell", "pilgrim", "candle", "abbot"}, []string{"Monks' barley bread and honey", "Lentil pottage, Fridays only", "Pilgrim's cake, said to keep a week"}},
	"underworld": {[]string{"crooked", "shady", "blind", "loaded"}, []string{"rat", "cutpurse", "dice", "knife"}, []string{"Rat-on-a-stick (it is chicken; probably)", "Gutter stew, two coppers, no questions", "Black pudding, very black"}},
	"frontier":   {[]string{"wild", "howling", "lone", "mossy"}, []string{"elk", "trapper", "wolf", "axe"}, []string{"Venison haunch, shot this morning", "Bear sausage and fried mushrooms", "Trail bread with dried berries"}},
	"arcane":     {[]string{"enchanted", "arcane", "inky", "glowing"}, []string{"owl", "quill", "familiar", "wand"}, []string{"Soup that changes flavour as you eat it", "Sizzling salamander skewers", "Scholar's toast, with ink-black jam"}},
	"gothic":     {[]string{"mourning", "grim", "lamplit", "hollow"}, []string{"raven", "coffin", "bat", "bone"}, []string{"Blood sausage with a garlic sauce", "Grave-dirt potatoes, roasted", "Black cherry tart, very sour"}},
	"war":        {[]string{"broken", "iron", "veteran", "bloodied"}, []string{"shield", "sergeant", "spear", "drum"}, []string{"Barracks hash, salted to death", "Hardtack soaked in gravy", "Mutton and campaign beans"}},
	"road":       {[]string{"weary", "dusty", "wandering", "rolling"}, []string{"wagon", "mule", "milestone", "lantern"}, []string{"Carter's pie, enough for two", "Spiced lamb from the eastern road", "Travel cakes, good for a week"}},
	"fey":        {[]string{"moonlit", "dancing", "dreaming", "laughing"}, []string{"toadstool", "hare", "fox", "piper"}, []string{"Honey cakes that taste of summer", "Mushroom tart, very green", "Elderflower soup, served cold"}},
	"desert":     {[]string{"sunburnt", "golden", "thirsty", "veiled"}, []string{"camel", "scorpion", "date palm", "lamp"}, []string{"Lamb with apricots and saffron rice", "Flatbread from the stone oven, with dates", "Roasted locusts in honey, a delicacy"}},
	"north":      {[]string{"frozen", "roaring", "bearded", "grey"}, []string{"walrus", "longship", "mammoth", "skald"}, []string{"Whale blubber, rendered, an acquired taste", "Smoked mutton and turnip mash", "Rye bread and herring, frozen and thawed"}},
}

func (th *storyTheme) tavernAdjs() []string  { return tavernThemeWords[th.id].adjs }
func (th *storyTheme) tavernNouns() []string { return tavernThemeWords[th.id].nouns }
func (th *storyTheme) dishes() []string      { return tavernThemeWords[th.id].dishes }

var tavernParts = []string{"rest", "beard", "head", "tail", "folly", "fancy", "luck", "nest", "revenge", "secret", "lament", "ransom", "wake", "welcome", "shadow", "tooth"}
var tavernNumbers = []string{"two", "three", "four", "five", "seven", "nine", "twelve", "hundred"}
var tavernPlurals = []string{"drowned cats", "jolly drunkards", "brothers", "crowns", "bells", "blind mice", "pigeons", "barrels", "sisters", "lanterns", "kings", "hangmen", "goats", "fiddlers", "magpies", "widows"}
var tavernWheres = []string{"well", "moon", "hedge", "boot", "bottle", "attic", "rain", "barrel", "bog", "pantry", "pulpit", "pie"}
var tavernOddNames = []string{
	"The Last Honest Man", "Nobody's Inn", "The Place With The Door", "The Wrong Turn", "Mother Hollin's Kitchen",
	"The Second-Best Bed", "The Unfinished Ballad", "The Drowned Rat Who Lived", "The Sober Dragon", "The Bucket of Blood",
	"The Inn of the Slow Clock", "The Goblin Who Paid", "The Quiet Woman (Sign Has No Head)", "The Kettle That Wouldn't",
	"The Whatnot", "The Elf and Safety", "The Philosopher's Groan", "The Dog That Waited", "The Old Problem", "Fortune's Fool",
}

var tavernSigns = []string{
	"A painted sign of a fox in a nightcap, swinging on one chain",
	"A real anchor nailed over the door",
	"A sign so faded the name is a guess; locals argue about it",
	"A carved wooden bear, life size, wearing a hat someone keeps replacing",
	"A crude drawing of a mug, for those who cannot read",
	"A sign showing a beautiful woman that has been repainted, badly, with a moustache",
	"A lantern with coloured glass that throws the name across the street",
	"A sign with a hole through it, from an arrow, kept on purpose",
	"A brass bell instead of a sign; ring for service, says the plaque",
	"A sign showing three different animals, painted over each other by three different owners",
	"An upturned boat for a porch, the name painted on the keel",
	"A skull, possibly real, with a candle in it",
	"Nothing at all: everybody simply knows",
}

var tavernSights = map[string][]string{
	"squalid":     {"Straw on the floor and something living in the straw", "A single room with a fire that smokes back in", "Benches made from old doors on barrels"},
	"poor":        {"A low, smoky room with sagging beams", "Bare tables scrubbed pale, and a fire that is trying its best", "Mismatched stools and one good chair the owner guards"},
	"modest":      {"A warm common room with a long oak bar", "Whitewashed walls hung with copper pans", "A cosy room of nooks and settles, with a big hearth"},
	"comfortable": {"A handsome room with glass in the windows and rushes on the floor", "Polished tables, good candles and a gallery above", "A hall with tapestries, a minstrels' corner and a dog by the fire"},
	"wealthy":     {"Panelled walls, silver candlesticks and liveried staff", "A mirrored bar, velvet booths and a fountain of wine", "A grand room with a painted ceiling and a harpist who is actually good"},
}

var tavernSightDetails = []string{
	"a stuffed owlbear head over the bar, wearing a garland", "a notice board crowded with bounties and lost cats", "a map of the region with someone's notes all over it",
	"dozens of tankards hanging from hooks, each named", "a broken sword mounted over the fireplace", "a cat asleep on the money box",
	"a portrait of the founder whose eyes have been scratched out", "a corner booth no one sits in", "dried hops and herbs hanging from every beam",
	"a chalk tally of who owes what behind the bar", "a stage made of crates", "a crack in the wall someone has painted a door around",
	"a ship in a bottle the size of a barrel", "a goblin skull used as a candle-holder", "a sign: NO WIZARDRY INDOORS",
}

var tavernSounds = []string{
	"A fiddler playing the same jig for the fourth time", "A table of dwarves singing about a mine, in harmony",
	"The fire crackling and a dog snoring", "An argument about a horse that has been going on, apparently, for three years",
	"Dice rattling and somebody swearing about them", "Absolute silence, which stops when the party walks in",
	"A parrot that knows one dirty word and uses it well", "A blind harpist playing something sad and beautiful",
	"Laughter from a back room that stops whenever the door opens", "Rain on the roof and the creak of the sign outside",
	"Someone very bad at a flute, determinedly improving", "Mugs banged on tables in rhythm, for a drinking game",
	"The landlord's wife and landlord fighting in the kitchen, loudly, lovingly",
}

var tavernSmells = []string{
	"Woodsmoke, wet dog and roasting onions", "Beer, old beer and much older beer", "Fresh bread, sweat and pipe smoke",
	"Clove-studded oranges and spilled wine", "Fish, unmistakably", "Pine resin and leather", "Burnt sugar and boiling fat",
	"Lavender, strewn on the floor to hide something worse", "Tallow candles and damp wool", "Spices from somewhere far away",
	"Mud, horse and hot stew", "Incense, oddly, and nobody will say why",
}

var tavernKnownFor = []string{
	"A pie so good that a duke once tried to buy the cook", "Never closing, not once, in a hundred years", "Fights; the furniture is nailed down",
	"Its cellar, which is bigger than the building", "A ghost who pays for drinks", "The best ale in three counties, and the worst wine",
	"Being where the adventurers' guild was founded, supposedly", "A bet on the wall no one has ever won",
	"Its rooms, which are cheap because of the noises", "A cook who used to be a pirate", "Its cat, who has a title",
	"Being neutral ground: no fighting, or the landlord's daughter deals with you", "A drink that once killed a giant",
	"Storytelling nights, where the best liar drinks free", "Its strict rule against singing, which is always broken",
}

var dishSignatures = []string{
	"the landlord's famous pie (nobody knows what is in it)", "a stew that has been cooking, continuously, for eleven years",
	"three-cheese toast, very greasy, very good", "a whole roast fowl, if you are quick", "dumplings the size of fists",
	"pickled eggs, a jar of them, on the bar", "sausages of disputed origin", "a pudding that has to be set on fire",
}
var dishPreps = []string{"slow-roasted", "pickled", "salt", "smoked", "honey-glazed", "spiced", "boiled", "fried", "stewed", "braised",
	"peppered", "devilled", "cider-braised", "herb-crusted", "charred", "potted", "jellied", "baked", "curried", "creamed"}
var dishBases = []string{"mutton", "eel", "boar", "pigeon", "pork belly", "trout", "rabbit", "goose", "beef shin", "oxtail", "duck",
	"venison", "carp", "goat", "cabbage", "mushrooms", "turnips", "chicken", "pike", "lamb's kidneys"}
var dishSides = []string{"with black bread", "with mashed turnip", "with buttered leeks", "on a trencher", "with pickled onions",
	"with a mountain of peas", "and dumplings", "with plum sauce", "with roast apples", "and chips of fried potato",
	"in a pastry coffin", "with mustard that bites back", "with barley and gravy", "with whatever is in season", "with burnt onions",
	"with crackling", "and a boiled egg", "with horseradish", "on toasted bread", "with cheese melted over"}
var dishNotes = []string{"the cook's pride", "best eaten quickly", "large", "small", "not for the faint of heart", "a local secret",
	"locals swear by it", "visitors swear at it", "only on market days", "it will come with a story", "spicier than it sounds",
	"ask for the burnt bit", "served with a warning", "enough for two, or one dwarf"}

var drinkKinds = []string{"ale", "stout", "cider", "mead", "porter", "wine", "brandy", "perry", "gin", "bitter", "grog", "whiskey"}
var drinkNames = []string{"gravelbeard", "widowmaker", "old peculiar", "dragonsbreath", "goblin's ruin", "mother's milk", "thunderhead",
	"tanglefoot", "sheepdip", "bishop's finger", "black sheep", "hob's nob", "copper kettle", "wolfsbane", "sunrise", "lantern",
	"fool's gold", "lazy hare", "drowned man", "wizard's sleeve"}
var drinkAdjs = []string{"dark", "golden", "cloudy", "spiced", "strong", "sweet", "bitter", "smoky", "sour", "old", "green", "red",
	"oak-aged", "honeyed", "dangerous", "watered"}
var drinkNotes = []string{"brewed in the back", "the regulars' favourite", "makes dwarves weep", "do not light a pipe near it",
	"served in a horn", "tastes better than it smells", "tastes worse than it smells", "they will not tell you the recipe",
	"by the jug only", "a single cup is plenty", "hangovers guaranteed", "smooth", "imported, allegedly", "brewed with a little magic",
	"half price if you can finish it standing"}

var tavernStaff = []string{
	"a pot-boy who knows everyone's business and sells it for sweets", "a cook who never comes out of the kitchen, and swears in Dwarvish",
	"a serving girl saving for a sword", "a bouncer the size of a door who reads poetry", "the landlord's mother, who runs everything really",
	"a stable-hand who talks to the horses and gets answers", "an elderly minstrel paid in soup", "a barmaid who used to be an assassin, probably",
	"a nervous apprentice brewer with singed eyebrows", "twins who pretend to be one person to work double shifts",
	"a half-orc chef with delicate hands and a pastry gift", "a gnome who keeps the accounts in a ledger bigger than she is",
}

var patronDoings = []string{
	"Arguing with a friend about whose dog is smarter", "Drinking alone and writing a letter they keep crossing out",
	"Losing at dice, cheerfully", "Winning at dice, nervously", "Sharpening a knife that is already very sharp",
	"Asleep face-down in a bowl of stew", "Trying to sell a map to anyone who will listen", "Reading aloud from a book of terrible poetry",
	"Teaching a parrot to say something rude", "Watching the door", "Eating enough for three people", "Telling a ghost story badly",
	"Mending a boot by the fire", "Sketching the room", "Proposing marriage to the barmaid, again", "Whittling a tiny horse",
	"Crying quietly into an ale", "Recruiting for a dangerous job with poor pay", "Quietly counting the exits", "Arm-wrestling all comers",
	"Pretending not to listen to the next table", "Playing chess against themselves and losing", "Trying to start a song nobody knows",
	"Showing off a scar and telling three different stories about it", "Feeding a cat under the table", "Writing in a ledger, very fast",
	"Waiting for someone who is very late", "Haggling over the price of a room", "Practising a speech under their breath",
	"Sleeping with one eye open", "Trying to get a dog to dance", "Telling fortunes for a copper", "Planning a robbery very loudly",
}

var patronQuirks = []string{
	"Laughs like a donkey and knows it", "Wears a hat indoors and will fight anyone who mentions it", "Calls the barkeep 'Mother', whatever their age",
	"Insists on paying for everything in buttons", "Toasts every new arrival, by name if they can guess it", "Sits with a dog that is plainly someone else's",
	"Eats the garnish first, always", "Refers to themselves as 'this old soldier', despite being nineteen", "Hums along to the music half a beat behind",
	"Has a very small cat in their coat pocket", "Keeps glancing at a locket and snapping it shut", "Speaks only in questions after the third drink",
	"Is visibly allergic to the cat and refuses to move", "Writes down every new word they hear", "Offers everyone a pinch of snuff, constantly",
	"Wears armour to dinner, all of it", "Corrects everyone's stories with the 'real' version", "Weeps at every song, even the cheerful ones",
}

var tavernTroubles = []string{
	"The cellar has flooded and the good ale is floating somewhere in the dark",
	"The cook quit at noon and {bartender} is cooking, badly",
	"A wedding party is booked for tonight and the groom has not turned up",
	"The tax collector is in the corner, drinking slowly and watching the till",
	"Someone stole the tavern's sign last night, and {bartender} is offering a free barrel for its return",
	"Rats have got into the flour, and the bread is suspiciously crunchy",
	"The chimney is blocked, and every fire fills the room with smoke",
	"Two rival guilds have both booked the back room for the same hour",
	"A noble's horse threw a shoe outside, and the noble is demanding the landlord fix it personally",
	"{bartender}'s mother has arrived for a surprise visit and is reorganising everything",
	"A brawl last night broke half the chairs; people are sitting on barrels",
	"The new barrel of ale has gone sour, and someone has to break it to the regulars",
	"A guest died in the night upstairs; {bartender} has not told anyone yet",
	"The well has started tasting of copper",
	"A bard has been booked who is, it turns out, terrible, and has been paid in advance",
	"The tavern's dog has gone missing, and so has a leg of ham",
	"A city inspector is due at sundown about 'the incident'",
	"The roof is leaking directly onto the bar, and a bucket is filling fast",
	"Somebody has been watering down the ale, and {bartender} suspects everyone",
	"A drunk wizard turned the bar's cat into a goat and has fallen asleep before turning it back",
	"The lock on the strongbox has been forced, and nothing is missing - which is more worrying",
	"A caravan of thirty people has arrived wanting rooms; there are eight",
	"The ale delivery is three days late and the carter's horse came back alone",
	"A ghost has started rearranging the tankards every night, and this morning it spelled a word",
	"The bouncer has fallen in love and is useless",
	"{bartender} owes money to someone who just walked in and sat down at the bar",
	"The tavern has been booked for a funeral wake, and the deceased has just walked in",
	"A dog-fight is being arranged in the stable, and {bartender} wants it stopped without a fight",
}

var tavernTonights = []string{
	"A storytelling contest; the prize is a year's free ale", "A travelling theatre performing a play about a local scandal, loudly",
	"A wake for a man who is not quite dead", "An arm-wrestling tournament with a mysterious champion", "Card night: high stakes in the back room",
	"A wedding feast that half the village is gatecrashing", "A lecture by a 'famous explorer' who is clearly lying",
	"Nothing planned - which is when things happen", "A harvest dance in the yard", "A recruiting sergeant buying drinks for anyone who signs",
	"A singing duel between two bards who hate each other", "The monthly meeting of the Ancient Order of Sheep-Fanciers",
	"A pie-eating contest; last year's winner is back with a grudge", "A fortune-teller reading palms by the hearth",
	"A masked dance, and nobody is who they seem", "A charity collection for the widows of the mine collapse",
}
