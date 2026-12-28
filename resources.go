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
	Resources []Resource
}

// topics is the curated emergency list. To suggest something new, add it here.
// Prefer official or widely reviewed sources, and say which country they
// are written for.
var topics = []Topic{
	{"Health and first aid", []Resource{
		{"wikipedia_en_medicine", "nopic", "WikiMed: Wikipedia's medical articles, without images (not official)"},
		{"wikipedia_fr_medicine", "nopic", "WikiMed in French, without images (not official)"},
		{"medlineplus.gov_en_all", "", "MedlinePlus: health information from the US National Library of Medicine"},
		{"nhs.uk_en_medicines", "", "NHS Medicines A to Z: how medicines work and how to take them (UK)"},
		{"zimgit-medicine_en", "", "Field and emergency medicine books, some old (unofficial collection, mostly US)"},
	}},
	{"Water and food", []Resource{
		{"zimgit-water_en", "", "Collecting and purifying water: documents, some old (unofficial collection, mostly US)"},
		{"zimgit-food-preparation_en", "", "Food storage and cooking with limited supplies (unofficial collection)"},
		{"usda-2015_en", "", "USDA guide to safe home canning, 2015 (US)"},
	}},
	{"Emergency planning", []Resource{
		{"ready.gov_en_all", "", "Ready.gov: plans and kits for disasters (US)"},
		{"beready.campaign.gov.uk_en_all", "", "Be Ready: official preparedness advice (UK)"},
		{"zimgit-post-disaster_en", "", "Documents for after a disaster (unofficial collection)"},
	}},
	{"Repairs, power and communication", []Resource{
		{"ifixit_en_all", "", "iFixit repair guides, written by its community"},
		{"ifixit_fr_all", "", "iFixit repair guides in French, written by its community"},
		{"energypedia_en_all", "nopic", "Energypedia: off-grid and renewable energy (community wiki)"},
		{"ham.stackexchange.com_en_all", "", "Amateur radio questions and answers from Stack Exchange users"},
	}},
}

const (
	mapPrefix = "maps_en_"
	worldMap  = "maps_en_all"
)
