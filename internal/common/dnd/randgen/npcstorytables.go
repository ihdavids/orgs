package randgen

// The tables behind characters with a story (npcstory.go). All our own.
//
// Lines are templates answered by storyCast.fill: {first} and {name} are the
// character, {they}/{them}/{their} their pronouns with {is}/{was}/{has}/{s}
// agreeing ("{they} keep{s}" is "she keeps", "they keep"); {other}, {ofirst},
// {rel} ("her sister"), {othey}, {owas} the person from their past; {place},
// {place2}, {faction}, {object}, {job} the rest of the cast.
//
// Backstories are told in the past tense, so only {was} has to agree there;
// quirks are fragments with the verb already in the third person ("Counts
// every coin twice"), which reads right for anyone.

type storyTheme struct {
	id, label string
	jobs      []string
	// place names: a start and an end, put together
	placeA, placeB []string
	factions       []string
	objects        []string
	origins        []string
	turns          []string
	nows           []string
	situations     []string
	wants          []string
	quirks         []string
	secrets        []string
	phrases        []string
	looks          []string
}

type storyRel struct{ f, m, n string }

// Someone from the past, as a woman, a man or neither.
var storyRelations = []storyRel{
	{"sister", "brother", "sibling"},
	{"twin sister", "twin brother", "twin"},
	{"mother", "father", "parent"},
	{"daughter", "son", "child"},
	{"wife", "husband", "spouse"},
	{"first love", "first love", "first love"},
	{"old mentor", "old mentor", "old mentor"},
	{"former partner", "former partner", "former partner"},
	{"best friend", "best friend", "best friend"},
	{"rival", "rival", "rival"},
	{"apprentice", "apprentice", "apprentice"},
	{"aunt", "uncle", "guardian"},
	{"cousin", "cousin", "cousin"},
	{"old captain", "old captain", "old captain"},
	{"betrothed", "betrothed", "betrothed"},
	{"patron", "patron", "patron"},
	{"oath-sister", "oath-brother", "oath-sibling"},
	{"childhood friend", "childhood friend", "childhood friend"},
}

// ---- the common tables ---------------------------------------------------------

var storyObjects = []string{
	"a cracked pocket watch that runs backwards", "a child's wooden horse, worn smooth",
	"a letter that was never opened", "a ring cut in half", "a key to a door that burned down",
	"a lock of silver hair in a twist of paper", "a deck of cards with one queen missing",
	"a tin whistle with a dent in it", "a map with one island inked out", "a pressed blue flower",
	"a coin from a kingdom that no longer exists", "a bone dice that always rolls a three",
	"a portrait with the face scratched away", "a glass eye in a velvet pouch",
	"a seal ring bearing someone else's crest", "a scrap of a wedding veil",
	"a sword hilt with no blade", "a prayer book with notes in the margins in another hand",
}

var storyOrigins = []string{
	"{first} was born in {place}, the youngest of seven, and learned early that the loudest voice gets fed",
	"{first} grew up in {place} above a shop that sold everything and nothing, watching what people bought when they thought no one was looking",
	"{first} was left as a baby on the steps of a temple in {place}, wrapped in a cloak far too fine for a foundling",
	"{first} grew up on the road between {place} and {place2}, never in one bed for more than a week",
	"{first} was raised in {place} by {rel}, {other}, who taught {them} everything except how to say goodbye",
	"{first} came into the world during the great flood of {place}, and the midwives said it meant luck. It has not, so far",
	"{first} was the child of two quarrelling scholars in {place}, and learned to read before {they} could walk",
	"{first} spent {their} childhood in {place} as the only {race} on the street, and learned to be either invisible or unforgettable",
	"{first} was born to money in {place}, and lost all of it before {they} {was} old enough to spend any",
	"{first} grew up in a lighthouse outside {place}, with gulls for company and {rel}, {other}, for everything else",
	"{first} was raised among travelling players, and played a corpse in four hundred performances before {they} got a line",
	"{first} grew up in {place}, apprenticed at nine to a cruel master and at twelve to a kind one",
}

var storyTurns = []string{
	"At nineteen {they} fell in with {faction}, and by twenty {they} owed them more than {they} could ever repay",
	"Then {rel}, {other}, vanished one night, leaving only {object} on the kitchen table",
	"Everything changed the winter {they} found {object} in the snow and took it home",
	"Years ago {they} took the blame for something {rel}, {other}, did, and spent three years in a cell in {place2} for it",
	"A fire took {their} home, {their} savings and {rel}; {they} {has} never said how it started",
	"{They} once saved the life of a stranger on the road to {place2}, and only later learned the stranger was a member of {faction}",
	"A wager in a {place2} tavern won {them} a deed to a property no one has ever been able to find",
	"{They} {was} betrothed to {other} until the morning of the wedding, when one of them did not come",
	"A fever swept through {place} and {they} {was} the only one in the house who woke up",
	"{They} found {their} true calling by accident, after a mistake that should have killed {them}",
	"A travelling fortune-teller told {them} {they} would die in {place2}, and {they} {has} avoided it ever since",
	"{They} won a duel {they} should have lost, against someone {faction} had bet heavily on",
	"For a while {they} {was} famous, briefly and for the wrong reasons, all across {place2}",
	"{They} spent a year working for {faction} before learning what they really did with what {they} delivered",
}

var storyAfters = []string{
	"{They} still keep{s} {object}, though {they} will not say why",
	"{They} never went back to {place2}, and change{s} the subject when anyone mentions it",
	"Some nights {they} still write{s} letters to {other} that {they} never send{s}",
	"{They} learned two things from it: to trust nobody quickly, and to always know where the back door is",
	"{Their} hands still shake when {they} smell{s} smoke",
	"It left {them} with a scar, a debt and a story that changes every time {they} tell{s} it",
	"{They} {has} made a sort of peace with it, the way you make peace with a bad knee",
}

var storyNows = []string{
	"These days {they} work{s} as {ajob} in {place}, and {they} {is} very good at it",
	"Now {they} {is} {ajob} in {place}, respected, a little feared, and lonelier than anyone guesses",
	"{They} settled in {place} as {ajob}, and tell{s} everyone {they} {is} happy, often enough to be suspicious",
	"Now {they} {is} {ajob}, and {has} built a quiet, careful life that one knock at the door could undo",
	"{They} {is} {ajob} now, and keep{s} a packed bag under the bed just in case",
	"These days {they} {is} the best {job} in {place}, and would give it all up to see {other} once more",
}

var storySituations = []string{
	"{They} {is} three days from a debt falling due, and the people {they} owe do not send reminders",
	"Someone has been leaving {them} anonymous gifts, each one a little more personal than the last",
	"{They} just received a letter in {other}'s handwriting, and {other} has been dead for six years",
	"{They} {is} looking for someone discreet to carry a sealed box to {place2}, and {is} offering far too much",
	"{They} witnessed something in an alley last night and {is} trying very hard to look like {they} didn't",
	"A stranger with {faction}'s mark asked about {them} by name at the gate this morning",
	"{They} {has} lost {object} and {is} turning the town upside down to find it before anyone notices",
	"{They} {is} trying to sell something {they} should not own to someone {they} should not trust",
	"{Their} landlord has been found dead, and the watch has decided {they} look{s} like a good answer",
	"{They} {is} quietly preparing to leave {place} for good, and need{s} someone to cover for {them} for one night",
	"{They} accidentally insulted a local power and {has} until sundown to make it right",
	"{They} {is} trying to find out who has been using {their} name in {place2}",
	"{They} {has} just won a great deal of money and {is} starting to realise that is its own kind of trouble",
	"{They} {is} hiding a wounded stranger in the back room and {has} not decided whether to trust them",
}

var storyWants = []string{
	"To be left alone, which {they} will never be",
	"Enough money to buy back the family name",
	"To find out what really happened to {other}",
	"A quiet death in a warm bed, a very long time from now",
	"Revenge, served slowly and without witnesses",
	"To be taken seriously, just once, by the people who matter",
	"To see the sea before {they} die{s}",
	"Forgiveness, though {they} would never ask for it",
	"To prove {rel} wrong about {them}",
	"Out. Out of {place}, out of {their} life, out of {their} own skin",
	"To protect the one person {they} still love{s}",
	"Something {they} cannot name, and it keeps {them} up at night",
}

var storySecrets = []string{
	"{They} {is} not who {they} claim{s} to be: the real {first} died in {place2}, and {they} took the name",
	"{Other} is alive, and {they} {has} known where for years",
	"{They} {has} been writing to {faction} every week, and not about the weather",
	"{Object_cap} is stolen, and its owner is still looking for it",
	"{They} {has} a child in {place2} that no one here knows about",
	"{They} started the fire that everyone in {place} still talks about",
	"{They} {is} deeply in debt to {faction}, and {has} been paying it off with other people's secrets",
	"{They} can do a little magic, and {is} terrified someone will find out",
	"{They} {was} paid to watch the party the moment they arrived, and {has} been reporting on them since",
	"The story about {other} is a lie; {they} made it up to cover what really happened",
	"{They} {is} dying, slowly, and {has} told no one",
	"{They} {has} buried a fortune under a tree outside {place}, and drew the only map",
	"{They} {is} the anonymous benefactor half of {place} has been thanking for years",
	"{They} once killed a man in {place2}, in self-defence, and fled before anyone could ask",
	"{They} {is} in love with someone {they} absolutely should not be",
	"{Their} name is on a list kept by {faction}, and {they} do{es} not yet know what the list is for",
}

var storyQuirks = []string{
	"Counts every coin twice, then once more for luck",
	"Names every animal {they} meet{s}, and remembers the names years later",
	"Never sits with {their} back to a door, and gets visibly agitated if made to",
	"Hums the same four bars of a song over and over, and does not know the rest",
	"Collects buttons from everyone {they} meet{s}, asking politely first",
	"Speaks to {their} own shadow when {they} think{s} no one is watching",
	"Keeps a running tally of every lie {they} {has} told, carved into a stick",
	"Eats everything in alphabetical order",
	"Laughs a beat too late at every joke, as if it took a moment to arrive",
	"Always knows the exact time without a clock, and is always right",
	"Sniffs things before touching them: food, letters, people",
	"Sketches the faces of strangers on any scrap to hand, and gives them the drawing",
	"Refuses to say the name of any god aloud, and coughs politely when others do",
	"Taps every doorframe twice before passing through it",
	"Cannot abide silence and fills it with weather facts",
	"Ties a knot in a cord for every favour owed, and wears the cord at {their} wrist",
	"Answers every question with a question, until {they} trust{s} you",
	"Keeps a pet beetle in a matchbox and consults it on decisions",
	"Always pays in exact coin, and is offended by change",
	"Mispronounces one common word, confidently, every time",
	"Wears one glove, and will not explain which hand or why",
	"Apologises to furniture after bumping into it",
	"Quotes a book nobody else has ever heard of, constantly",
	"Writes down everything anyone promises {them}, in a little black book",
	"Has a different nickname for each person in the room within ten minutes",
	"Salts everything heavily, including things that should not be salted",
	"Will not step on cracks, and has turned it into an elegant sort of dance",
	"Gives directions entirely by landmarks that no longer exist",
	"Is unfailingly polite to cats and openly rude to dogs",
	"Keeps a small stone in {their} cheek while thinking",
	"Stops mid-sentence to listen to birdsong, then carries on exactly where {they} left off",
	"Calls everyone 'cousin', including people {they} clearly dislike{s}",
	"Spins a ring on the table while bargaining, and stops it dead to close a deal",
	"Cannot tell a story without acting out all the parts",
	"Keeps a tiny ledger of everyone's birthdays, and never misses one",
	"Laughs at {their} own bad luck as if it were a friend's joke",
}

// How someone sounds: the delivery, then a habit of speech.
var voiceDeliveries = []string{
	"Low and unhurried, like someone used to being obeyed",
	"Quick and clipped, swallowing the ends of words",
	"Warm and husky, as if every sentence is a confidence",
	"High and bright, rising at the end of every statement like a question",
	"Gravelly, from the back of the throat, with long pauses to breathe",
	"Soft enough that people lean in, which is the point",
	"Booming, pitched for a room three times the size",
	"Precise and over-enunciated, every consonant crisp",
	"Sing-song and lilting, a little too cheerful",
	"Flat and dry, never changing pitch even for a joke",
	"Breathless and eager, tripping over {their} own words",
	"Slow and drawled, stretching the vowels like warm toffee",
	"A rasping whisper, as if {their} voice was lost to shouting long ago",
	"Formal and old-fashioned, as if reading from a proclamation",
	"Nasal and fussy, with a small sniff before disagreeing",
	"Rich and musical, a trained singer's voice used for ordinary things",
	"Hoarse and cheerful, with a laugh that breaks through every few words",
	"Measured and gentle, like someone talking down a skittish horse",
	"Sharp and quick to interrupt, never quite finishing a sentence before starting the next",
	"Deep and resonant, with a habit of letting the last word hang",
}

var voiceHabits = []string{
	"Never uses anyone's name, only 'friend' or 'you there'",
	"Starts every answer with 'Well, now…'",
	"Repeats the last word anyone says to {them}, thoughtfully",
	"Swears by obscure saints nobody has heard of",
	"Ends sentences with 'and that's the truth of it'",
	"Talks about {self} in the third person when nervous",
	"Mixes up common sayings and does not notice",
	"Uses far too many long words, about half of them correctly",
	"Answers questions a moment before they are finished",
	"Laughs softly through the nose before saying anything unpleasant",
	"Drops into a whisper for anything important, even in an empty room",
	"Clicks {their} tongue to mark the end of a thought",
	"Counts things off on {their} fingers, even when there is only one thing",
	"Gives everything a price, out loud",
	"Pauses mid-sentence to correct {their} own grammar",
	"Hums agreement instead of saying yes",
	"Calls the party by their professions: 'Sword', 'Books', 'Pockets'",
	"Speaks in proverbs, some of them apparently invented on the spot",
	"Says 'mark me' before anything {they} want{s} remembered",
	"Trails off and lets the listener finish the thought",
}

var voicePhrases = []string{
	"Nothing's free, and the cheap things cost the most.",
	"I've seen worse. Not much worse, mind.",
	"Ask me again tomorrow.",
	"Some doors you don't knock on twice.",
	"Don't make me say it twice, I won't.",
	"Luck's just a debt that hasn't come due.",
	"Funny you should ask.",
	"Everyone's honest until the price is right.",
	"I don't remember, and I'd thank you not to remind me.",
	"Good. Good. Now what?",
}

var lookBuilds = []string{
	"Tall and stooped, as if apologising for the height",
	"Short and broad, built like a well-made barrel",
	"Wiry and restless, never quite still",
	"Heavy-set and slow-moving, with surprising grace",
	"Lean as a fence post, all elbows and knuckles",
	"Small and neat, every hair in its place",
	"Big-shouldered and soft-spoken, larger than {they} seem{s} to want to be",
	"Gaunt, with the careful movements of someone recovering from illness",
	"Round-faced and rosy, the picture of good health",
	"Weathered and sun-browned, with deep lines around the eyes",
	"Pale and sharp-featured, with a habit of standing very straight",
	"Unremarkable at first glance, and hard to describe afterwards",
}

var lookDetails = []string{
	"A burn scar curls up one side of {their} neck",
	"{Their} eyes are two different colours, one grey, one amber",
	"{They} wear{s} a coat that was clearly tailored for someone else",
	"Ink stains on every finger, and a quill tucked behind one ear",
	"A jagged silver streak runs through {their} hair",
	"{They} {has} a gold tooth that catches the light whenever {they} smile{s}",
	"{They} walk{s} with a cane topped with a carved fox's head",
	"Tattooed stars run across {their} knuckles, one missing",
	"{They} smell{s} faintly of cloves and wood smoke",
	"Freckles everywhere, and a broken nose set slightly crooked",
	"{They} wear{s} too many rings, none of them matching",
	"A pair of spectacles with one lens cracked, never replaced",
	"Hair braided with tiny brass bells that chime when {they} move{s}",
	"{Their} clothes are patched, but every patch is beautifully embroidered",
	"Missing the tip of one ear, and wears an earring in what is left",
	"A faded military sash, worn every day despite the stains",
}

// ---- the themes ----------------------------------------------------------------

var storyThemes = []storyTheme{
	{
		id: "harbour", label: "Harbour & smugglers",
		jobs:     []string{"harbour pilot", "net-mender", "customs clerk", "smuggler", "dockside fence", "ship's carpenter", "tavern keeper by the quay", "lighthouse keeper", "fishmonger", "salvage diver"},
		placeA:   []string{"Salt", "Gull", "Brine", "Anchor", "Low", "Tide", "Wrack", "Cobble"},
		placeB:   []string{"reach", "haven", "mouth", "wick", "port", "hithe"},
		factions: []string{"the Lantern Brotherhood", "the Harbour Guild", "the Grey Sail company", "the Tidewardens", "the widow Corvane's crews"},
		objects:  []string{"a brass spyglass with a cracked lens", "a captain's logbook with the last pages torn out", "a whalebone comb carved with a ship's name", "a sealed bottle with a map inside", "a lead diving weight engraved with initials"},
		origins: []string{
			"{first} was born on a fishing boat during a squall off {place}, and the crew still argue over who caught {them}",
			"{first} grew up mending nets on the quays of {place}, listening to sailors lie about the sea",
			"{first} was raised by a harbour widow in {place} who took in every orphan the tide brought her",
		},
		turns: []string{
			"At sixteen {they} signed on with a ship bound for {place2}; it came back with half its crew and none of its cargo",
			"{They} once ran a cargo of something {they} {was} never told about for {faction}, and the ship sank the night after",
			"{Rel_cap}, {other}, went down with a ship called the Gull's Reply, and {they} {was} meant to be aboard",
		},
		nows: []string{
			"Now {they} {is} {ajob} in {place}, and know{s} every crate that comes in without paperwork",
			"These days {they} {is} {ajob} on the {place} waterfront, and still checks the horizon every morning",
		},
		situations: []string{
			"A ship {they} {was} paid to guide in tonight is carrying something {faction} would kill for, and {they} {has} just been offered twice as much to run it aground",
			"{They} found a body tangled in the harbour chains this morning, wearing {their} own coat",
			"The tide brought back {object}, which {they} last saw going over the side with {other}",
			"{They} need{s} three strong backs for a night's work that pays well and asks no questions",
		},
		wants:   []string{"A ship of {their} own, with no one's name on it but {theirs}", "To find out who sank the ship {they} should have been on"},
		quirks:  []string{"Rolls with the floor as if it were a deck, even on dry land", "Ties fiddly sailors' knots in anything to hand while talking", "Spits over {their} left shoulder whenever someone mentions drowning"},
		secrets: []string{"{They} {has} been passing harbour patrol times to {faction} for years", "The wreck everyone mourns was scuttled, and {they} drilled the holes", "{They} know{s} exactly where the drowned cargo lies, and {has} been bringing it up one crate at a time"},
		phrases: []string{"Tide waits for no purse.", "The sea keeps what it wants.", "Fair winds, and keep your hand on your purse."},
		looks:   []string{"Rope-calloused hands and a tattoo of a compass rose on one forearm", "Salt-bleached hair and a face burnt dark by a hundred summers"},
	},
	{
		id: "court", label: "Nobles & intrigue",
		jobs:     []string{"court herald", "lady's maid", "valet", "minor baron", "tutor to a noble house", "royal perfumer", "seneschal", "court poet", "duelling master", "keeper of the household accounts"},
		placeA:   []string{"High", "Rose", "Silver", "King's", "Gilt", "Ivory", "Swan", "Amber"},
		placeB:   []string{"court", "gate", "mere", "holm", "spire", "field"},
		factions: []string{"House Varennes", "the Order of the Gilded Rose", "the Queen's Hand", "the Lords of the Lower Table", "the Duchess's quiet friends"},
		objects:  []string{"a signet ring from a house that was disgraced", "a fan with a cipher painted into its folds", "a love letter signed with a royal initial", "a poisoner's ring with an empty hollow", "a miniature portrait of a child no one acknowledges"},
		origins: []string{
			"{first} was born a fifth child of a noble house in {place}, close enough to power to smell it and too far down to taste it",
			"{first} grew up below stairs in a great house in {place}, learning that servants hear everything",
			"{first} was raised at court in {place} as a ward of {faction}, a hostage in all but name",
		},
		turns: []string{
			"A careless word at a feast in {place2} ruined {their} family, and {they} {has} never learned who repeated it",
			"{They} {was} the go-between in an affair between {other} and someone far too important, until one of the letters went astray",
			"{They} won the favour of {faction} by keeping a secret, and {has} been paying for the honour ever since",
		},
		nows: []string{
			"Now {they} {is} {ajob} in {place}, smiling through every banquet and remembering every slight",
			"These days {they} serve{s} as {ajob}, invisible, indispensable and keeping notes",
		},
		situations: []string{
			"A masked ball is tomorrow night and {they} {has} been asked to make sure a particular guest does not leave it",
			"{They} {has} intercepted a letter that would topple {faction}, and does not yet know who to sell it to",
			"{They} need{s} someone unknown at court to deliver a gift, because whoever delivers it will be watched",
			"{They} {has} just been named heir to an estate {they} did not know existed, and three cousins want {them} dead about it",
		},
		wants:   []string{"A seat at the high table, and to watch the people who laughed at {them} pour {their} wine", "To clear {their} family's name, whatever it costs"},
		quirks:  []string{"Curtsies or bows to people far below {their} station, which unsettles them enormously", "Fans {self} in a precise rhythm that is, in fact, a code", "Never eats anything at a feast that {they} did not see someone else eat first"},
		secrets: []string{"{They} {is} the true-born heir of {faction}, swapped in the cradle", "{They} poisoned someone at court, years ago, and the wrong person hanged for it", "{They} write{s} the anonymous verses mocking the court that everyone is trying to trace"},
		phrases: []string{"How very interesting.", "One hears things.", "Do sit. We have so much to not talk about."},
		looks:   []string{"Lace at the cuffs, faintly yellowed, carefully mended", "A beauty mark that is painted on, and moves slightly from day to day"},
	},
	{
		id: "temple", label: "Faith & temples",
		jobs:     []string{"acolyte", "temple archivist", "pilgrim guide", "relic keeper", "hedge priest", "bell-ringer", "healer of the poor", "confessor", "inquisitor's clerk", "keeper of the temple gardens"},
		placeA:   []string{"Saint ", "Holy", "Candle", "Bell", "Mercy", "Dawn", "Chapel", "Pale"},
		placeB:   []string{"wold", "ford", "minster", "brook", "light", "cross"},
		factions: []string{"the Order of the Unbroken Flame", "the Grey Sisters", "the Church Militant", "the Choir of Silence", "the Pilgrims of the Seventh Stair"},
		objects:  []string{"a saint's finger bone in a silver box", "a prayer rope with one bead of black glass", "a torn page of a forbidden gospel", "a holy symbol melted out of shape", "a pilgrim's badge from a shrine that never existed"},
		origins: []string{
			"{first} was given to the temple in {place} at seven, in payment of a vow {their} parents made in a bad winter",
			"{first} grew up ringing the bells of {place}, and still wakes at every hour",
			"{first} was a foundling raised by {faction}, who said {they} {was} found beside a weeping statue",
		},
		turns: []string{
			"During a plague year {they} prayed for {rel}, {other}, and {other} died anyway; {they} {has} not prayed in earnest since",
			"{They} saw a miracle in {place2} that the church declared a fraud, and {they} {was} told to forget it",
			"{They} {was} sent by {faction} to carry a relic to {place2}, and arrived with an empty box",
		},
		nows: []string{
			"Now {they} {is} {ajob} at {place}, faithful in every word and doubtful in every thought",
			"These days {they} {is} {ajob}, tending to the poor and asking no one for anything",
		},
		situations: []string{
			"A relic in {their} keeping began to weep blood three nights ago, and {they} {has} told no one",
			"{They} heard a confession last night that names a murderer, and {their} vows forbid {them} to repeat it",
			"{Faction_cap} will send an inquisitor to {place}, and {they} {has} a book under the floor that must not be found",
			"Pilgrims are dying on the road to the shrine, and the temple's answer is to pray harder",
		},
		wants:   []string{"A sign. Any sign. Just one", "To leave the order without breaking the only promise {they} ever kept"},
		quirks:  []string{"Blesses food, doors and occasionally people without seeming to notice", "Keeps count of everyone's sins on a set of prayer beads, and sighs when the count rises", "Walks barefoot, even in snow, as a penance {they} won't explain"},
		secrets: []string{"{They} stopped believing years ago, and leads the prayers anyway", "The healing miracles at the shrine are {their} doing, with herbs and a steady hand", "{They} {is} the child of the high priest, and the high priest knows it"},
		phrases: []string{"The gods are listening. Mostly.", "Peace be on this house, and on its locks.", "Every sinner is a saint who hasn't finished yet."},
		looks:   []string{"Undyed robes worn soft and a shaved head growing back in uneven patches", "Calloused knees and a faint smell of incense that never quite washes out"},
	},
	{
		id: "underworld", label: "Thieves & the underbelly",
		jobs:     []string{"pickpocket", "fence", "forger", "rat-catcher", "gambling-den croupier", "information broker", "debt collector", "lock-breaker", "street-corner fortune-teller", "dealer in stolen pets"},
		placeA:   []string{"Rat", "Mud", "Gutter", "Lantern", "Crook", "Ash", "Soot", "Black"},
		placeB:   []string{"row", "end", "wharf", "lane", "bottom", "warren"},
		factions: []string{"the Quiet Hand", "the Ninth Lantern", "the Rat Kings", "the Velvet Debt", "Mother Gall's children"},
		objects:  []string{"a set of lockpicks with one pick snapped", "a ledger of everyone who owes the guild", "a weighted dice that cost a man his hand", "a forged writ of pardon with the name left blank", "a guild token carved from a knucklebone"},
		origins: []string{
			"{first} was born in {place} and picked {their} first pocket at five, mostly to see if {they} could",
			"{first} grew up running messages for {faction} in {place}, too young to be suspected and too quick to be caught",
			"{first} was the child of a famous burglar from {place}, and inherited the reputation without any of the money",
		},
		turns: []string{
			"A job in {place2} went wrong and {rel}, {other}, took the fall; {they} {has} never been sure {other} was meant to",
			"{They} skimmed from {faction} once, only once, and {has} been paying it back with favours ever since",
			"{They} {was} caught, branded and released, and the brand is the only honest thing about {them}",
		},
		nows: []string{
			"Now {they} {is} {ajob} in {place}, and know{s} the price of everyone in it",
			"These days {they} {is} {ajob}, with friends in low places and a knife in each boot",
		},
		situations: []string{
			"{Faction_cap} put a price on {their} head over a misunderstanding, and {they} {has} two days to clear it up",
			"{They} {has} a buyer for something that has not been stolen yet, and need{s} help stealing it",
			"Someone is killing fences in {place}, one a night, and {they} {is} next on any sensible list",
			"{They} {has} lifted a purse holding a letter {they} very much wish{es} {they} had not read",
		},
		wants:   []string{"One last job, the big one, and then a farm somewhere very far away", "To run {faction} {self}, one day"},
		quirks:  []string{"Shakes hands warmly and checks {their} own rings afterwards", "Knows the exact worth of anything {they} look{s} at, and says it under {their} breath", "Sits on tables, never chairs, to see over the crowd"},
		secrets: []string{"{They} {is} an informant for the city watch, and {has} been for years", "{They} {has} been stealing from {faction} under their noses, and hiding it in the one place they'd never look", "{They} {was} the one who sold {other} out"},
		phrases: []string{"Everything's for sale; the trick is knowing the currency.", "I never saw you, and you never paid me.", "Mind your pockets, love. Not from me. From them."},
		looks:   []string{"A brand on the back of one hand, mostly hidden by a fingerless glove", "Quick eyes that never stay on anything for long"},
	},
	{
		id: "frontier", label: "Frontier & the wilds",
		jobs:     []string{"trapper", "border scout", "homesteader", "ferryman", "trading-post keeper", "beast tamer", "woodcutter", "hedge witch", "bounty hunter", "map-maker"},
		placeA:   []string{"Elk", "Thorn", "Pine", "Wolf", "Far", "Stone", "Bramble", "Hollow"},
		placeB:   []string{"ridge", "fall", "hold", "crossing", "stead", "watch"},
		factions: []string{"the Wardens of the Wild", "the Iron Road Company", "the hill clans", "the Free Trappers", "the Old Ones of the wood"},
		objects:  []string{"a wolf's tooth on a leather thong", "a hand-drawn map of the wilds with a red circle on it", "a bow too heavy for anyone but its maker to draw", "a sack of seed from the old country", "a bear-claw knife with a cracked handle"},
		origins: []string{
			"{first} was born in a sod house outside {place}, where the nearest neighbour was a day's walk and a river away",
			"{first} grew up on the edge of the wild beyond {place}, raised as much by the forest as by {rel}, {other}",
			"{first} came west to {place} as a child in a wagon train, and was one of eleven who arrived out of forty",
		},
		turns: []string{
			"A hard winter took the homestead, the herd and {rel}; {they} walked out of the snow in spring and kept walking",
			"{They} guided a survey party for {faction} into the deep woods, and only {they} came back",
			"{They} once spent a whole summer lost beyond {place2}, and came back changed in ways {they} won't discuss",
		},
		nows: []string{
			"Now {they} {is} {ajob} near {place}, and trust{s} the trees more than the people",
			"These days {they} {is} {ajob}, living alone and liking it, mostly",
		},
		situations: []string{
			"Something has been taking livestock from the farms around {place}, and it leaves tracks {they} {has} never seen",
			"{Faction_cap} will push a road through land {they} swore to protect, and the surveyors arrive tomorrow",
			"A child went missing in the woods two days ago and {they} {is} the only one who still thinks she is alive",
			"{They} {has} found an old stone circle no map shows, and the birds will not go near it",
		},
		wants:   []string{"To be buried under {their} own trees", "To keep {faction} out of the valley for one more year"},
		quirks:  []string{"Speaks to animals in a low, reasonable voice, and seems to get answers", "Cannot sleep under a roof, and beds down in the yard", "Sniffs the wind before answering any question about the weather, or anything else"},
		secrets: []string{"{They} made a bargain with something in the forest, and the payment is due soon", "{They} {was} the one who led {faction}'s surveyors into the old woods, knowing what lived there", "{They} {is} not as human as {they} look{s}, by a little"},
		phrases: []string{"Wild doesn't care if you're brave.", "Listen. Hear that? Neither do I. That's bad.", "Road goes both ways, friend."},
		looks:   []string{"Buckskins worn shiny at the knees and a hat with a hawk's feather", "Hands scarred by traps and a smile with two teeth missing"},
	},
	{
		id: "arcane", label: "Scholars & magic",
		jobs:     []string{"apprentice wizard", "alchemist", "librarian", "astrologer", "scribe of forbidden texts", "wand-maker", "familiar breeder", "illusionist for hire", "lecturer at the academy", "collector of curiosities"},
		placeA:   []string{"Star", "Quill", "Rune", "Lamp", "Glass", "Sage", "Ember", "Vellum"},
		placeB:   []string{"hall", "tower", "keep", "rest", "gate", "ward"},
		factions: []string{"the Collegium Arcanum", "the Circle of the Sealed Eye", "the Brass Lodge", "the Invisible Faculty", "the Society for Improbable Studies"},
		objects:  []string{"a spellbook written in a cipher no one has broken", "a crystal that hums when someone lies nearby", "a homunculus in a jar, very much alive", "a burnt fragment of a summoning circle", "an hourglass whose sand runs upward"},
		origins: []string{
			"{first} grew up in {place} as the child of a hedge-mage who could light a candle and nothing else, and swore to do better",
			"{first} was found at eight reading in the library of {place} at midnight, with no idea how {they} had got in",
			"{first} was apprenticed at twelve to a wizard in {place} who forgot about {them} for a decade",
		},
		turns: []string{
			"An experiment in {place2} went catastrophically wrong, and {they} {was} blamed for a fire {they} only partly started",
			"{They} discovered something in the archives of {faction} that {they} {was} not meant to read, and were quietly expelled",
			"{Rel_cap}, {other}, vanished mid-spell, and {they} {has} spent years trying to finish the incantation",
		},
		nows: []string{
			"Now {they} {is} {ajob} in {place}, brilliant, broke and three months behind on the rent",
			"These days {they} {is} {ajob}, chasing a theory everyone else has given up on",
		},
		situations: []string{
			"An experiment of {theirs} has escaped, and {they} would very much like it back before anyone notices it is loose",
			"{They} {is} trying to get into a sealed library vault, and the guards cannot be bribed but might be distracted",
			"{They} {has} been having the same dream as {other}, who has been dead for ten years, and the dream has instructions",
			"{Faction_cap} will examine {their} research tomorrow; half of it is brilliant and the other half is stolen",
		},
		wants:   []string{"To be proved right, publicly, in front of {faction}", "To bring {other} back, and damn the consequences"},
		quirks:  []string{"Takes notes on conversations as they happen, including this one", "Has singed eyebrows that have never quite grown back", "Corrects people's pronunciation of spell names, gently and constantly"},
		secrets: []string{"{Their} greatest discovery was stolen from {other}'s notes", "{They} {has} a demon bound in {object}, and it is getting stronger", "{They} failed every exam at the academy and forged {their} credentials"},
		phrases: []string{"Fascinating. Terrible, but fascinating.", "Theoretically, it shouldn't explode.", "Don't touch that. Or that. Actually, don't touch anything."},
		looks:   []string{"Robes stained with something that glows faintly in the dark", "Spectacles pushed up into wild hair and another pair hanging round the neck"},
	},
	{
		id: "gothic", label: "Haunted & gothic",
		jobs:     []string{"gravedigger", "undertaker", "lamp-lighter", "governess of an old house", "vampire hunter", "night watchman", "spiritualist", "taxidermist", "keeper of a crumbling manor", "bone-setter"},
		placeA:   []string{"Raven", "Grim", "Mourn", "Hollow", "Crow", "Shade", "Moss", "Black"},
		placeB:   []string{"moor", "fen", "barrow", "hollow", "mire", "kirk"},
		factions: []string{"the Order of the Silver Nail", "the Mourners' Guild", "House Morrow", "the Night Choir", "the Society of the Last Rite"},
		objects:  []string{"a silver nail wrapped in a strip of shroud", "a music box that plays a song no one taught it", "a locket that is always cold", "a mourning brooch woven from someone's hair", "a mirror that has been painted over"},
		origins: []string{
			"{first} grew up in the shadow of the old manor at {place}, where the lights in the east wing still come on at night",
			"{first} was born on the darkest night of a cold year in {place}, and the village has never quite looked at {them} straight since",
			"{first} was raised by {rel}, {other}, an undertaker in {place} who talked to the dead as kindly as the living",
		},
		turns: []string{
			"{They} spent one night in the old house on a dare, and came out at dawn with white streaks in {their} hair",
			"{Rel_cap}, {other}, was buried in {place2}, and the next week {they} saw {othem} in the market",
			"{They} hunted a creature for {faction} for three years, and in the end it let {them} live, which was worse",
		},
		nows: []string{
			"Now {they} {is} {ajob} in {place}, quiet, careful and never out after dark without salt",
			"These days {they} {is} {ajob}, and the dead seem to like {them} better than the living do",
		},
		situations: []string{
			"Graves in {place} are being opened from the inside, and {they} {is} the only one who has noticed the pattern",
			"{They} {has} been hired to sit with a dying lord tonight, and the lord has begged {them} not to let anyone else in",
			"A portrait in the manor has started to change, and this morning it was smiling",
			"{They} {is} looking for someone brave or foolish to help carry a coffin that keeps getting heavier",
		},
		wants:   []string{"To finally sleep through a night", "To lay {other} to rest, properly this time"},
		quirks:  []string{"Lays a pinch of salt on every windowsill {they} pass{es}", "Speaks of the dead in the present tense", "Keeps every mirror in {their} home covered"},
		secrets: []string{"{They} {is} already dead, and {has} not quite noticed", "{They} {has} been feeding something in the crypt, and it is very grateful", "{They} made the pact that cursed the manor, to save {other}"},
		phrases: []string{"The dead are patient. The living, less so.", "Bolt the door. No, both bolts.", "It's only the wind. Usually."},
		looks:   []string{"Black clothes gone grey with age and a face that has forgotten how to be surprised", "A pallor that no amount of sun seems to touch"},
	},
	{
		id: "war", label: "Soldiers & the war's end",
		jobs:     []string{"veteran sergeant", "army cook", "deserter", "field surgeon", "quartermaster", "mercenary captain", "war widow", "armourer", "drill instructor", "camp follower turned merchant"},
		placeA:   []string{"Iron", "Red", "Shield", "Bastion", "Crown", "Spear", "March", "Broken"},
		placeB:   []string{"field", "fort", "gate", "wall", "ford", "bridge"},
		factions: []string{"the Ninth Legion", "the Free Company of the Torn Banner", "the King's Own", "the veterans' brotherhood", "the Ashen Guard"},
		objects:  []string{"a dented helmet with a crossbow bolt still in it", "a medal for a battle that was officially never fought", "a regimental banner, burnt at one edge", "a letter home that was never posted", "a surgeon's saw kept bright and sharp"},
		origins: []string{
			"{first} grew up in {place} in a family that had sent a child to every war for a hundred years",
			"{first} joined the army at fourteen, lying about {their} age to a recruiter who knew and did not care",
			"{first} was born in a soldiers' camp outside {place}, and the drums were {their} first lullaby",
		},
		turns: []string{
			"At the siege of {place2}, {they} held a gate for a day and a night, and lost {rel}, {other}, holding it",
			"{They} deserted {faction} the night before a battle that everyone else died in",
			"{They} {was} decorated for a victory that {they} know{s} was a massacre",
		},
		nows: []string{
			"Now {they} {is} {ajob} in {place}, and still wakes before dawn for a roll call that never comes",
			"These days {they} {is} {ajob}, trying to remember how peace is supposed to feel",
		},
		situations: []string{
			"{They} {has} recognised a former officer in {place}, living under a false name, and {is} deciding what to do about it",
			"Old comrades from {faction} keep turning up dead, and {they} {is} on the list of those who were there",
			"{They} {is} trying to raise money to bring the bodies home from {place2}",
			"A war that was supposed to be over has sent a rider to {place}, and {they} {is} the only one who can read the code",
		},
		wants:   []string{"A pension, a garden, and no more drums", "For someone to admit what happened at {place2}"},
		quirks:  []string{"Stands to attention when anyone raises their voice", "Sleeps with {their} boots on", "Polishes the same buckle over and over while talking"},
		secrets: []string{"{They} {was} the one who gave the order that lost the battle", "{They} {is} still taking pay from {faction}, as a spy among veterans", "{Other} did not die at {place2}; {they} left {othem} there"},
		phrases: []string{"Seen it. Done it. Buried it.", "Eyes front.", "There's no glory. There's just the ones who come home."},
		looks:   []string{"A face rebuilt after a wound, the work of a skilled but hurried surgeon", "Close-cropped hair and the posture of someone who expects to be inspected"},
	},
	{
		id: "road", label: "Merchants & the road",
		jobs:     []string{"caravan master", "travelling tinker", "spice merchant", "wandering minstrel", "money-changer", "caravan guard", "cart-wright", "peddler of miracle cures", "innkeeper on the high road", "courier"},
		placeA:   []string{"Cross", "Mile", "Way", "Market", "Wagon", "Toll", "Coin", "Dust"},
		placeB:   []string{"stead", "end", "bury", "cross", "ford", "well"},
		factions: []string{"the Silk Road Consortium", "the Tinkers' Compact", "the Highway Guild", "the Golden Scale bank", "the Free Merchants of the East"},
		objects:  []string{"a merchant's scale with one pan slightly heavier", "a ledger in a language only three people read", "a bolt of silk that no moth will touch", "a caravan's lucky charm, a carved wooden camel", "a promissory note for a staggering sum"},
		origins: []string{
			"{first} was born in the back of a caravan wagon somewhere between {place} and {place2}, and nobody wrote down where",
			"{first} grew up in {place} counting coins at {their} family's market stall, faster than anyone could cheat {them}",
			"{first} ran away from {place} with a travelling show at ten, and has never really stopped running",
		},
		turns: []string{
			"Bandits took a caravan {they} {was} leading on the road to {place2}, and {faction} still holds {them} responsible for the loss",
			"{They} made one brilliant trade that made {their} fortune, and one stupid one that lost it",
			"{They} {was} partners with {rel}, {other}, until {other} ran off with the strongbox and the best mule",
		},
		nows: []string{
			"Now {they} {is} {ajob} working the road out of {place}, and know{s} every inn, ambush spot and toll-keeper on it",
			"These days {they} {is} {ajob}, never in one town long enough to be disappointed by it",
		},
		situations: []string{
			"{Their} caravan leaves at dawn and two of {their} guards have just quit; {they} {is} hiring, now, no questions",
			"{They} {has} been sold a crate of goods that turns out to contain something alive",
			"A rival from {faction} spread word that {their} goods are cursed, and nobody in {place} will buy",
			"{They} need{s} a letter carried to {place2} faster than any courier can manage, and {is} paying in rare spices",
		},
		wants:   []string{"To retire rich in a town with a sea view", "To beat {faction} at their own game, just once"},
		quirks:  []string{"Bites every coin, even copper", "Haggles over everything, including gifts", "Knows a cousin in every town, all of whom seem to be real"},
		secrets: []string{"{They} {has} been smuggling something under {faction}'s seal without their knowledge", "{Their} miracle cure actually works, and {they} {has} no idea why", "{They} {was} the one who sold the caravan route to the bandits"},
		phrases: []string{"Everything has a price, and today it's a bargain.", "Coin's coin, friend.", "I'll lose money on this, but I like your face."},
		looks:   []string{"Dust in every crease and a hat with a very wide brim", "A purse on a chain, three more hidden, and a smile for every customer"},
	},
	{
		id: "fey", label: "Fey-touched & folklore",
		jobs:     []string{"village wise-woman", "changeling", "piper", "beekeeper", "toymaker", "keeper of the standing stones", "dream-reader", "seller of charms", "midwife", "miller who hears the river"},
		placeA:   []string{"Thistle", "Moon", "Bramble", "Elder", "Willow", "Hazel", "Foxglove", "Dew"},
		placeB:   []string{"dell", "brook", "dale", "green", "mere", "wood"},
		factions: []string{"the Court of Thorns", "the Hollow Queen's folk", "the Moonlit Circle", "the Seelie Court", "the Gentle Folk under the hill"},
		objects:  []string{"a ring of mushrooms pressed in a book", "a silver bell that only animals can hear", "a cup that is never empty of milk", "a ribbon that was given by a stranger at a crossroads", "a flute carved from a hollow bone"},
		origins: []string{
			"{first} was born in {place} on midsummer's eve, and the cradle was found full of meadowsweet in the morning",
			"{first} wandered into the woods outside {place} at six and came back at seven, not a day older",
			"{first} grew up in {place}, where every child is taught to leave milk on the step, and {they} {was} the only one who saw who drank it",
		},
		turns: []string{
			"{They} danced at a fey revel for one night, and came home to find twenty years had passed",
			"{They} made a bargain with {faction} to save {rel}, {other}, and the bargain had a clause {they} did not read",
			"{They} broke a fairy ring once, by accident, and {has} had odd luck ever since",
		},
		nows: []string{
			"Now {they} {is} {ajob} in {place}, kind to strangers and very careful with names",
			"These days {they} {is} {ajob}, never quite in step with the world around {them}",
		},
		situations: []string{
			"A stranger who casts no shadow has asked {them} to come and play at a wedding under the hill tonight",
			"{They} owe{s} {faction} a favour, and they have just come to collect it",
			"Every child in {place} has been humming the same tune for three days, and {they} know{s} where it comes from",
			"{They} {has} lost {their} name in a bargain and need{s} someone to win it back",
		},
		wants:   []string{"To get back the years {they} lost", "To end the bargain without anyone being hurt"},
		quirks:  []string{"Never says thank you, and is visibly pained when others do", "Turns {their} coat inside out before walking in the woods", "Always leaves a little of every meal on the plate, for someone else"},
		secrets: []string{"{They} {is} a changeling, and the real {first} is still under the hill", "{They} {has} promised {their} firstborn to {faction}, and {has} a firstborn now", "{They} {is} the one who opened the door between the worlds"},
		phrases: []string{"Mind the rings, and mind your manners.", "Names are precious. Don't go spending yours.", "Some gifts are just debts with a ribbon on."},
		looks:   []string{"Eyes the green of new leaves and a habit of going very still", "Flowers in {their} hair that never seem to wilt"},
	},
	{
		id: "desert", label: "Sand & ruins",
		jobs:     []string{"tomb-robber", "water-seller", "oasis guard", "dune guide", "scholar of the old empire", "glass-blower", "camel trader", "snake-charmer", "keeper of a desert shrine", "salt-merchant"},
		placeA:   []string{"Sun", "Dune", "Sand", "Scorpion", "Mirage", "Copper", "Palm", "Glass"},
		placeB:   []string{"well", "spire", "gate", "oasis", "step", "dune"},
		factions: []string{"the Brotherhood of the Scarab", "the Water Guild", "the Sultan's Eyes", "the Sand-Walkers", "the Keepers of the Buried Kings"},
		objects:  []string{"a scarab amulet that is warm to the touch", "a waterskin that never runs completely dry", "a broken tablet in the old imperial tongue", "a map drawn on a scrap of mummy linen", "a jar of sand from a city that sank"},
		origins: []string{
			"{first} was born at the oasis of {place}, where water is worth more than gold and twice as fought over",
			"{first} grew up in a caravanserai in {place}, sleeping among camels and stories",
			"{first} was raised among the ruins outside {place} by a family that has robbed the same tomb for six generations",
		},
		turns: []string{
			"A sandstorm buried the expedition {they} {was} guiding to {place2}, and {they} dug {their} way out alone",
			"{They} opened a tomb for {faction} and saw what was inside, and has not slept in the dark since",
			"{Rel_cap}, {other}, sold {them} to a slaver for a barrel of water during the long drought; {they} {has} not forgotten",
		},
		nows: []string{
			"Now {they} {is} {ajob} in {place}, with sand in {their} boots and a fortune somewhere under the dunes",
			"These days {they} {is} {ajob}, and the desert seems to make way for {them}",
		},
		situations: []string{
			"The wells of {place} are drying up one by one, and {they} {is} sure someone is doing it on purpose",
			"{They} {has} found the entrance to a tomb that is not on any map, and needs help before {faction} finds it too",
			"Something walked out of the dunes last night wearing the face of {other}",
			"{They} {is} looking for guards for a crossing to {place2}, and is honest enough to say most don't come back",
		},
		wants:   []string{"To find the lost city {their} family has searched for for generations", "Water rights at {place}, for ever"},
		quirks:  []string{"Never wastes a drop of water, and watches others drink with pain", "Reads the future in the patterns of spilled sand", "Speaks to snakes as old friends"},
		secrets: []string{"{They} {has} already found the lost city, and {is} keeping it for {self}", "{They} {is} the last descendant of the buried kings", "{They} poisoned a well, once, and people died"},
		phrases: []string{"The sand remembers.", "Drink when you can. Not when you want to.", "May your shadow be long and your water cool."},
		looks:   []string{"Robes the colour of dust and eyes rimmed with kohl against the glare", "Skin cracked by sun, and a jewelled dagger far too fine for {their} station"},
	},
	{
		id: "north", label: "Frost & the north",
		jobs:     []string{"whaler", "skald", "ice-fisher", "reindeer herder", "jarl's huscarl", "runecarver", "sled-driver", "shipwright", "seer", "mead-hall keeper"},
		placeA:   []string{"Frost", "Snow", "White", "Rime", "Wolf", "Storm", "Ice", "Grey"},
		placeB:   []string{"heim", "fjord", "hold", "vik", "garth", "mark"},
		factions: []string{"the Jarl's hall", "the Wolf-Brothers", "the Ice Witches of the north", "the Whale-Road Raiders", "the Circle of the Long Night"},
		objects:  []string{"an axe with runes nobody can read", "a whale's tooth scrimshawed with a map", "a cloak of white bear fur", "a drinking horn rimmed in silver", "a rune-stone carved with a curse"},
		origins: []string{
			"{first} was born in {place} during the long night, when the sun did not rise for forty days",
			"{first} grew up in a longhouse in {place}, listening to the skalds and dreaming of the whale-road",
			"{first} was raised by {rel}, {other}, a whaler from {place} who taught {them} to read the ice",
		},
		turns: []string{
			"{They} went raiding with {faction} at sixteen, and came home with a scar, a sword and a blood-feud",
			"An avalanche buried {place2} and {they} dug for three days; {they} found everyone except {other}",
			"{They} broke an oath sworn on a ring, and the north does not forget an oath-breaker",
		},
		nows: []string{
			"Now {they} {is} {ajob} in {place}, telling the old stories better than anyone",
			"These days {they} {is} {ajob}, waiting for the thaw that never quite comes",
		},
		situations: []string{
			"The ice on the fjord is cracking early this year, and {they} {has} seen shapes moving beneath it",
			"{They} {is} honour-bound to fight a duel at dawn and {is} looking for someone to stand second",
			"An old blood-feud has woken again, against {faction}, and {they} {is} the eldest of {their} line",
			"{They} need{s} someone to sail with {them} to {place2} before the sea freezes over",
		},
		wants:   []string{"A song about {their} deeds, sung long after {they} {is} gone", "To end the feud without the last of {their} kin dying"},
		quirks:  []string{"Toasts the dead before every drink", "Cannot abide warm rooms, and opens every window", "Carves tiny runes into anything wooden {they} sit{s} at"},
		secrets: []string{"{They} {is} the oath-breaker the skalds sing about, under another name", "{They} {has} bargained with the Ice Witches for {their} life, and the price is coming", "{Other} did not die in the avalanche; {they} {has} been sending {othem} money ever since"},
		phrases: []string{"Winter takes the weak and the careless.", "Skål! To the dead, and to us who aren't yet.", "Fate's spun. All we pick is how we meet it."},
		looks:   []string{"Hair in thick braids wound with iron rings, and a bear-tooth at the throat", "Cheeks raw with windburn and eyes pale as winter sky"},
	},
}
