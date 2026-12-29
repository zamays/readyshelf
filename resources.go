package main

// Resource is a suggested download. Names are Kiwix catalog names; anything the
// catalog no longer lists is left out of the menu.
type Resource struct {
	Name    string
	Edition string
	About   string
}

// Topic groups suggestions under one question during setup.
type Topic struct {
	Title     string
	Note      string // a caution shown above the choices, if any
	Resources []Resource
}

// topics is the curated emergency list. To suggest something new, add it here.
// Prefer official or widely reviewed sources, and say which country they
// are written for.
var topics = []Topic{
	{Title: "Health and first aid", Resources: []Resource{
		{"wikipedia_en_medicine", "nopic", "WikiMed: Wikipedia's medical articles, without images (not official)"},
		{"wikipedia_fr_medicine", "nopic", "WikiMed in French, without images (not official)"},
		{"medlineplus.gov_en_all", "", "MedlinePlus: health information from the US National Library of Medicine"},
		{"nhs.uk_en_medicines", "", "NHS Medicines A to Z: how medicines work and how to take them (UK)"},
		{"zimgit-medicine_en", "", "Field and emergency medicine books, some old (unofficial collection, mostly US)"},
	}},
	{Title: "Water, cooking and preserving food", Resources: []Resource{
		{"zimgit-water_en", "", "Collecting and purifying water: documents, some old (unofficial collection, mostly US)"},
		{"zimgit-food-preparation_en", "", "Food storage and cooking with limited supplies (unofficial collection)"},
		{"usda-2015_en", "", "USDA guide to safe home canning, 2015 (US)"},
		{"cooking.stackexchange.com_en_all", "", "Cooking questions and answers from Stack Exchange users"},
		{"publicdomainrecipes.com_en_all", "", "Public Domain Recipes: everyday cooking (community collection)"},
	}},
	// Arranged like the chapters of a homesteading handbook.
	{Title: "Homesteading: growing, animals, foraging, hunting and fishing", Note: "Never eat a wild plant or mushroom on the strength of a book or website: have someone who knows local species confirm it. Hunting and fishing need licences and have seasons. Older books can give unsafe advice on food and medicine.", Resources: []Resource{
		{"gutenberg_en_lcc-s", "", "Project Gutenberg farming books, including hunting, fishing and trapping (old, public domain)"},
		{"cd3wdproject.org_en_all", "", "CD3WD: practical manuals on farming, food processing and village technology (older collection)"},
		{"appropedia_en_all", "maxi", "Appropedia: how-to wiki on self-reliant and sustainable living (community wiki)"},
		{"gardening.stackexchange.com_en_all", "", "Gardening questions and answers from Stack Exchange users"},
		{"gardenology.org_en_all", "full", "Gardenology: plant and gardening encyclopedia (community wiki)"},
		{"wikivet.net_en_all", "maxi", "WikiVet: animal health reference, written for veterinary students"},
		{"outdoors.stackexchange.com_en_all", "", "Outdoor questions and answers: camping, fishing and wild food, from Stack Exchange users"},
	}},
	{Title: "Emergency planning", Resources: []Resource{
		{"ready.gov_en_all", "", "Ready.gov: plans and kits for disasters (US)"},
		{"beready.campaign.gov.uk_en_all", "", "Be Ready: official preparedness advice (UK)"},
		{"zimgit-post-disaster_en", "", "Documents for after a disaster (unofficial collection)"},
	}},
	{Title: "Repairs, tools and power", Resources: []Resource{
		{"ifixit_en_all", "", "iFixit repair guides, written by its community"},
		{"ifixit_fr_all", "", "iFixit repair guides in French, written by its community"},
		{"energypedia_en_all", "nopic", "Energypedia: off-grid and renewable energy (community wiki)"},
		{"woodworking.stackexchange.com_en_all", "", "Woodworking questions and answers from Stack Exchange users"},
		{"zimgit-knots_en", "", "Illustrated guides to knots (unofficial collection)"},
	}},
	{Title: "Radio and communication", Note: "ReadyShelf also has a short radio guide built in: see Radio guide on the home page, or run \"readyshelf radio\".", Resources: []Resource{
		{"ham.stackexchange.com_en_all", "", "Amateur radio questions and answers from Stack Exchange users"},
		{"electronics.stackexchange.com_en_all", "", "Electronics questions and answers, for building and fixing radios (large)"},
	}},
}

const (
	mapPrefix = "maps_en_"
	worldMap  = "maps_en_all"
)
