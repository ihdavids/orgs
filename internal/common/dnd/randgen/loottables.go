package randgen

// The tables behind loot (loot.go). All our own.

// Gear worth taking, by challenge band: a quality, an item, a detail.
var gearQualities = [][]string{
	{"well-oiled", "patched but sturdy", "decent", "serviceable", "handsome", "freshly sharpened", "travel-worn", "carefully mended"},
	{"fine", "dwarf-forged", "masterwork", "silver-chased", "guild-marked", "beautifully balanced", "elf-made", "lacquered"},
	{"exquisite", "mithral-trimmed", "court-quality", "rune-etched", "gold-inlaid", "ancestral", "flawless", "temple-blessed"},
	{"legendary-quality", "adamantine-edged", "king's", "starmetal", "dragon-leather", "empire-era", "matchless", "jewelled"},
}

var gearItems = []string{
	"longsword", "hand crossbow", "shortbow", "set of thieves' tools", "lantern", "spyglass", "pair of riding boots",
	"chain shirt", "shield", "rapier", "warhammer", "set of calligrapher's supplies", "lute", "cloak", "hunting knife",
	"set of navigator's tools", "saddle", "cartographer's case", "alchemist's kit", "bedroll", "greataxe", "flail",
	"set of dice", "hourglass", "signal horn", "climbing harness", "fishing rod", "chess set", "tinderbox", "quarterstaff",
	"pair of gauntlets", "helm", "set of manacles", "brewer's kit", "set of surgeon's tools", "glaive", "tent", "trident",
}

var gearDetails = []string{
	"its grip wrapped in sharkskin", "stamped with a smith's mark nobody has used in a century", "with a name scratched on it, then scratched out",
	"still in its original oilcloth", "smelling faintly of lavender", "dented in exactly one place, as if it stopped one particular blow",
	"engraved with a hunting scene", "with a lock of hair tied to it", "carefully cleaned, as if the owner expected to need it",
	"inlaid with mother-of-pearl", "far too small for whoever carried it", "with a maker's guarantee tag still attached",
	"spattered with old wax", "wrapped in a love letter", "with tally marks cut into it, forty-one of them",
	"newer than everything else here", "stained a deep red that will not wash out", "decorated in a foreign style",
	"with the owner's initials picked out in brass tacks", "repaired with a mismatched part", "smelling of the sea",
}

var trinketTakes = []string{
	"Probably nothing.", "Someone kept it very carefully.", "The kind of thing you pick up and cannot quite put down.",
	"It was hidden better than the gold.", "It does not belong with the rest.", "Wrapped twice, as if precious.",
}

var magicLooks = []string{
	"It is warm to the touch, as if someone has just put it down", "A faint smell of rain follows it",
	"Its surface is worn smooth where generations of hands have held it", "It hums at the edge of hearing in moonlight",
	"Someone has wrapped it in a priest's stole", "Runes along it glow when an enemy is near, faintly",
	"It is far lighter than it should be", "Tiny stars seem to drift in its polish", "A maker's mark: a coiled serpent eating a key",
	"It has been repainted, badly, to look ordinary", "It is tied to a label in a scholar's hand: 'DO NOT'",
	"Frost forms on it in the dark", "Its leather wrappings are new; everything else is ancient",
	"A small bell is tied to it with red thread", "It leaves a faint afterimage when moved quickly",
}

// The places a hoard is found, and what keeps it.
var lootPlaces = []string{
	"in an iron-bound chest under a false floor", "sewn into the lining of a rotting mattress", "in a hollowed-out holy book",
	"at the bottom of a dry cistern, under a skeleton", "in a stack of urns, only one of which holds ashes", "inside a stuffed owlbear",
	"in a lead-lined box chained to a beam", "in a bricked-up alcove behind a tapestry", "in a pile on a bed of bones, as dragons keep it",
	"wrapped in a flag in a sea chest", "buried under a hearthstone", "inside a suit of armour that is still standing guard",
	"in a dozen small purses hung from the rafters", "in a locked music box the size of a coffin", "under a pile of old boots, deliberately unappealing",
	"in a reliquary on an altar to a forgotten god", "behind a waterfall, in a niche", "in a cask labelled 'vinegar'",
	"in a nest of rags in the wall, where a hoarding creature dragged it", "in a strongbox with seven keyholes, six of them false",
	"floating in a jar of brine", "in a mapmaker's case, rolled up inside the maps", "in a dead adventurer's pack, with their journal",
	"stacked neatly on a desk as if counted only moments ago", "in a stone coffer carved to look like a sleeping dog",
}

var lootGuards = []string{
	"A poison needle hides in the lock; a DC 15 Perception check notices the bead of green at its tip",
	"The lid is rigged to a bell in another room",
	"A mimic has learned to look like the box beside it",
	"Rot grubs have made a home in the coins",
	"It sits on a pressure plate; lifting it drops the portcullis",
	"A ghost counts it every night and will notice a coin missing",
	"Glyphs on the lid flare if anyone but the owner opens it",
	"A swarm of bats sleeps above it, and wakes to the clink of coin",
	"The floor around it is painted to look solid. It is not",
	"A note on top reads: 'Take one coin and go. I am watching.' Someone was",
}

var coinNotes = []string{
	"Half of it is old imperial coin, stamped with a weeping king",
	"The gold is wrapped in rolls of oilcloth, fifty to a roll",
	"Several coins have been clipped; a sharp-eyed merchant will notice",
	"The silver is tarnished black, as if it lay in a bog",
	"One gold piece is a forgery, very good, with lead at its heart",
	"A few coins are from a kingdom across the sea, and would interest a collector",
	"Every coin has a tiny hole punched through it, as if once strung",
	"The coins are sorted into neat stacks by year",
	"Someone has scratched a tally of names into the copper",
	"It smells strongly of fish",
	"Mixed in are wooden tokens from a gambling hall",
	"Each gold piece is still warm",
}

// ---- odd things ------------------------------------------------------------------

// Something to be strange, when the strangeness is not in a find already.
var oddBases = []string{
	"jade hair-comb", "silver hand mirror", "porcelain doll with one blue eye", "bronze bell", "music box", "pair of kid gloves",
	"carved walking stick", "bone flute", "ivory chess piece", "crystal decanter", "leather-bound diary", "wedding ring", "lantern with green glass",
	"silk scarf", "brass key", "painted fan", "pair of spectacles", "wooden mask", "silver locket", "hourglass", "copper kettle",
	"embroidered slipper", "deck of tarot cards", "ornate dagger", "fur-lined hat", "quill pen", "golden thimble", "lute string", "glass eye",
	"sword belt", "dented helm", "snow globe with a tiny castle inside", "teapot", "spinning top", "taxidermied raven", "lady's compact",
}

var cursedSeems = []string{
	"It looks valuable and well made", "It is beautiful, and it wants to be held", "It seems perfectly ordinary",
	"Anyone who sees it wants it, a little too much", "It glints invitingly from the pile", "It is the finest thing here, obviously",
	"It feels lucky", "A faint warmth comes from it, comforting", "It is exactly what the finder was hoping to find",
}

var curseEffects = []string{
	"Whoever owns it ages a year every time they lie",
	"Its bearer's shadow begins to act a moment late, then a moment early, then on its own",
	"Every coin its owner touches turns to lead by morning",
	"The bearer cannot speak above a whisper",
	"Dogs, horses and children fear the bearer on sight",
	"The bearer hears their own name whispered whenever they try to sleep, and gets no benefit from a long rest one night in three",
	"It slowly replaces the bearer's memories of home with memories of somewhere they have never been",
	"Whenever the bearer rolls a natural 20, someone they love feels a sharp pain",
	"Food turns to ash in the bearer's mouth unless they eat it alone, in the dark",
	"The bearer's reflection stops appearing, and then starts appearing in rooms they have left",
	"Any healing magic on the bearer heals only half as much, the other half going to whoever cursed it",
	"The bearer cannot willingly cross running water",
	"It cannot be put down: the bearer's fingers will not open",
	"The bearer becomes convinced one of their companions is plotting against them, and finds evidence everywhere",
	"Once a day, at a moment the DM chooses, the bearer must speak the absolute truth to the next question asked",
	"The bearer slowly turns to glass from the fingertips inward, over a month",
	"Every night it returns to the place it was found, and the bearer wakes knowing the way",
	"It draws lightning, storms and very bad luck at sea",
	"Its bearer's voice slowly becomes the voice of its previous owner",
	"The bearer has disadvantage on saving throws against charm, and something has been charming them for a while",
	"Plants wither where the bearer sleeps",
	"The bearer becomes unable to say the name of their god, their home or their mother",
	"Each time it is used, something small vanishes from the bearer's pack forever",
	"A creature from the place it was taken follows the bearer, always one room behind",
	"The bearer cannot refuse a wager",
	"Undead treat the bearer as one of their own, and so do the living, after a while",
	"It feeds on warmth: the bearer is always cold, and fires gutter around them",
}

var curseTriggers = []string{
	"the moment it is picked up", "when it is first used in anger", "at the first sunset after it leaves its hoard",
	"when its new owner speaks its old owner's name", "the first time it is sold, and then it is the buyer's problem as well",
	"when it is attuned to, or simply carried for a day", "when it is shown to anyone else",
	"at the next full moon", "when its bearer next sleeps", "when blood touches it", "the moment it is called beautiful",
	"when it crosses a threshold into a home", "after it has been carried a hundred miles",
}

var curseTells = []string{
	"Detect magic shows an aura of necromancy wrapped around something prettier",
	"Cats hiss at it",
	"Its previous owner's initials are scratched into the underside, and crossed out, and scratched in again",
	"It is very slightly heavier every morning",
	"In candlelight it casts no shadow",
	"Holy water steams where it touches it",
	"It is always found facing the door",
	"A sage who studies it for an hour goes pale and will not say why",
	"Frost forms on the inside of the bag it is kept in",
	"Anyone who sleeps near it dreams of a staircase going down",
	"A rhyme about it is still sung by children in the nearest village",
	"There are faint teeth marks on it, human",
}

var curseEnds = []string{
	"Return it to the grave it was taken from, with an apology spoken aloud",
	"Remove curse ends it, but the bearer loses the memory of the last day",
	"Give it freely to someone who knows what it is and takes it anyway",
	"Melt it in a forge fed with wood from a gallows",
	"Find the person who made it, if they are still alive, and ask nicely",
	"Carry it to the top of a mountain at dawn and leave it for the birds",
	"Complete the task its first owner died before finishing",
	"Drop it into the sea, where it will wait to be found again",
	"Break it under a full moon while saying its true name, written somewhere inside it",
	"Bury it at a crossroads with a gold piece for the ferryman",
	"Nothing ends it. It can only be passed on",
	"A priest of the god it insulted can lift it, for a service",
}

var specialGifts = []string{
	"Once a day it can be asked a question about the past, and answers in a voice like rustling paper",
	"Its bearer always knows which way is north, and which way home is",
	"It glows like a candle when someone nearby is lying, dimly",
	"Whoever holds it cannot be lost: they find their way out of any maze in time",
	"Once a week it can make one door open that should stay shut",
	"Its bearer can speak with birds, who are mostly gossips",
	"Its bearer has advantage on the first Charisma check made in any town",
	"Animals of the wild will not attack its bearer unprovoked",
	"Once, and only once, it can stop a killing blow, and then it shatters",
	"Its bearer can breathe underwater for an hour a day",
	"It makes any meal cooked with it taste like the eater's favourite",
	"Rain does not fall on its bearer, though everyone else gets soaked",
	"Its bearer cannot be charmed by anyone they have shared bread with",
	"It whispers the name of anyone who touches it",
	"Once a day its bearer can reroll a die, but must accept the second result",
	"It grants the bearer the ability to read any one language, chosen each dawn",
	"Its bearer's wounds close a little faster: they regain one extra hit point whenever they spend a Hit Die",
	"It sheds a soft light that only its bearer can see",
	"Plants turn towards it, and seeds sprout where it is buried for a night",
	"It can store one spell cast into it and release it a week later",
}

var specialMinds = []string{
	"It is awake: a sly, flattering mind that wants to be carried somewhere particular",
	"It has a mind of its own, old and tired, and talks in its sleep",
	"It is sentient, and deeply, embarrassingly in love with its new bearer",
	"It has an opinion about everything and the bearer will hear all of them",
	"A soldier's ghost lives in it, still waiting for orders",
	"It is aware, and it is frightened of something that is coming",
}

var specialHistories = []string{
	"It was carried by a hero who is remembered in a song nobody sings any more",
	"A queen pawned it once to pay for a war, and never redeemed it",
	"It was made as a wedding gift for a couple who never married",
	"Three temples have claimed it was stolen from them; two are lying",
	"It turns up in old paintings, always in the corner, always in a different hand",
	"A dragon's hoard ledger lists it as 'the good one'",
	"It was forged on the night the old empire fell, from the empire's crown",
	"A famous thief stole it four times from the same lord, out of spite",
	"It has been buried with its owner six times, and dug up six times",
	"It was lost for two hundred years at the bottom of a lake",
	"A bard won it in a contest against a devil, or so the bard says",
	"It was the last thing a lich made before becoming one",
}

var specialAdjs = []string{"Last", "Weeping", "Silver", "Hollow", "Laughing", "Sleeping", "Iron", "Midnight", "Wandering", "Faithful",
	"Crooked", "Burning", "Patient", "Drowned", "Golden", "Quiet", "Seventh", "Forgotten", "Unbroken", "Gentle"}
var specialNouns = []string{"Promise", "Lantern", "Oath", "Thorn", "Echo", "Heart", "Key", "Song", "Watch", "Crown", "Ember", "Witness",
	"Answer", "Shadow", "Tide", "Ward", "Bargain", "Debt", "Memory", "Compass"}
var specialPlaces = []string{"Marsh", "Tower", "Sea", "Throne", "Road", "Forge", "Garden", "Gate", "Mountain", "Abbey"}
var specialEpithets = []string{"Grandmother's Patience", "the Bishop's Regret", "Last Light of Corrow", "the Widow's Second Husband",
	"Old Faithful", "the Thing in the Box", "Kingmaker", "the Polite Knife", "Hope, Mostly", "the Long Goodbye", "Tomorrow's Warning"}

var sillyThings = []string{
	"a hat that is slightly too small for absolutely everyone",
	"a rubber chicken of remarkable quality",
	"a jar of pickled eyebrows, labelled 'emergency'",
	"a sword made entirely of cheese, well aged",
	"a monocle with no lens",
	"a self-stirring spoon that stirs everything, always",
	"a painting of a duck that follows you with its eyes",
	"a bag of marbles, each one a different tiny planet",
	"a wig that changes colour with its wearer's mood, unhelpfully",
	"a horn that plays only the first three notes of any song",
	"a boot with a fully furnished mouse house inside",
	"a book titled 'How To Be Taller', blank after page one",
	"a teacup that refills itself with lukewarm water",
	"a tiny crown for a cat, and a very offended cat-sized cloak",
	"a pair of socks that are never, ever a matching pair",
	"a compass that points to the nearest cake",
	"a scroll of fireball, written entirely in mime",
	"a dagger engraved 'Property of Keith'",
	"a set of wind chimes that only chime indoors",
	"a ladder of exactly one rung",
	"a love letter addressed to 'Occupant'",
	"a pet rock with a tiny knitted jumper and a name tag reading 'Gerald'",
	"a jar of fireflies that are, on closer inspection, tiny angry fairies",
	"a feather duster that sneezes",
	"an hourglass full of glitter that runs for exactly eleven minutes",
	"a spoon that is convinced it is a sword",
	"a portable hole, approximately the size of a coin",
	"a crystal ball that only shows what is behind you",
}

var sillyQuirks = []string{
	"It sings sea shanties when drawn, badly, and only knows one verse",
	"It insists, loudly, on being called 'Your Excellency'",
	"It sneezes whenever someone lies within ten feet",
	"It smells overwhelmingly of fresh bread, always",
	"Anyone holding it compulsively narrates their own actions in the third person",
	"It changes colour to match whatever its bearer last ate",
	"It glows brightly whenever the bearer is trying to sneak",
	"Once a day it produces a single, perfect strawberry",
	"Birds land on its bearer. All birds. Constantly",
	"It turns any drink poured near it into very weak tea",
	"It applauds, politely, whenever its bearer succeeds at anything",
	"It falls in love with every door it sees",
	"It whistles when the bearer is hungry",
	"It is ticklish",
	"It makes the bearer's footsteps sound like a squeaky toy",
	"Its bearer can, once a day, perfectly summon a single slightly damp sock",
	"It hiccups. No one knows how",
	"It loudly announces the bearer's arrival in every room",
	"It is always slightly sticky",
	"It speaks only in rhyming couplets, and it is not good at it",
}

var sillyTells = []string{
	"There is a note tied to it: 'You'll see.'", "A previous owner has written 'SORRY' on the bottom",
	"The goblins who had it had built a little shrine to it", "It came with a receipt",
	"It has clearly been thrown out of several better hoards", "Something in the pile is giggling",
	"It is labelled, in a wizard's hand: 'NOT AGAIN'", "It is the only clean thing here",
}

var sillyValues = []string{
	"1 cp, or priceless to the right buyer", "a collector in the capital would pay 50 gp, the fool",
	"worth exactly one good laugh", "a halfling would trade their second-best pie for it",
	"no merchant will touch it", "the bard will want it; the bard cannot have it",
}
