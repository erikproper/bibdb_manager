/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_config
 *
 * This module is concerned with general configuration parameters for handling BibTeX libraries.
 * Some of the things as presently set may be (partially) moved to a config file that is read when the application is started.
 * These are marked with (*)
 *
 * Creator: Henderik A. Proper (erikproper@gmail.com)
 *
 * Version of: 24.04.2024
 *
 */

package main

var (
	BibTeXAllowedEntryFields  map[string]TStringSet // Per entry type, the allowed fields
	BibTeXRequiredEntryFields map[string]TStringSet // Per entry type, fields that must not be empty
	//BibTeXImportFields       TStringSet            // Set of fields we would consider importing
	BibTeXAllowedFields     TStringSet // Aggregation of all allowed fields
	BibTeXMustInheritFields TStringSet //
	BibTeXMayInheritFields  TStringSet //
	BibTeXInheritableFields TStringSet //
	BibTeXAllowedEntries    TStringSet // Aggregation of the allowed entry types
	BibTeXBookish           TStringSet // All book-alike entry types
	BibTeXCrossreffer       TStringSet //
	BibTeXFieldMap          TStringMap // Mapping of field names, to enable aliases and automatic corrections
	BibTeXEntryMap          TStringMap // Mapping of entry names, to enable automatic corrections
	BibTeXDefaultStrings    TStringMap // The default string definitions that will be used when opening a BibTeX file
	BibTeXCrossrefType      TStringMap // Entry type mapping for crossrefs

	BibTeXFieldColumnWidth int // Computed at init: longest non-noise allowed field name length
)

const (
	NoKey = ""

	BibFileExtension           = ".bib"
	KeysFileExtension          = ".keys"        // pull-mode key/alias map (replaces legacy .map)
	SubsetStateExtension       = ".subset"      // common-ancestor fingerprint snapshot for subset sync (to be retired)
	SyncDbExtension            = ".sync"        // per-bib SQLite snapshot store for field-level three-way merge
	LocalGroupsExtension       = ".groups"      // per-subset local group memberships (group;canonicalKey CSV)
	LocalGroupsStructExtension = ".groupstruct" // verbatim jabref-meta grouping block from source bib
	cacheFileExtension         = ".sqlite3"
	SettingsFileExtension      = ".settings" // bootstrap file: the four folders and the display settings; formerly .folders
	FoldersFileExtension       = ".folders"  // legacy bootstrap paths file name; migrated to .settings on first run
	ConfigFileExtension        = ".config"   // reserved for sync-mode definitions (step 13.2+)
	LockFileExtension          = ".lock"
	tablesFolderSuffix         = ".tables"
	scriptsFolderSuffix        = ".scripts"

	// All exportable/importable tables live in <basename>.tables/ as CSV files,
	// named after their DB table (or "folders" for the bootstrap settings).
	ContributorsFilePath          = tablesFolderSuffix + "/contributors.csv"
	ContributorNamesFilePath      = tablesFolderSuffix + "/contributor_names.csv"
	ContributorIDOldiesFilePath   = tablesFolderSuffix + "/contributor_id_oldies.csv"
	ContributorORCIDSeenFilePath  = tablesFolderSuffix + "/contributor_orcid_seen.csv"
	SupersededFieldValuesFilePath     = tablesFolderSuffix + "/superseded_field_values.csv"
	EntryDoiAliasesFilePath       = tablesFolderSuffix + "/entry_doi_aliases.csv"
	FieldMappingsFilePath         = tablesFolderSuffix + "/field_mappings.csv"
	StateNamesFilePath            = tablesFolderSuffix + "/state_names.csv"
	StateCountriesFilePath        = tablesFolderSuffix + "/state_countries.csv"
	CountryNamesFilePath          = tablesFolderSuffix + "/country_names.csv"
	BooktitleCountryNamesFilePath = tablesFolderSuffix + "/booktitle_country_names.csv"
	KeyNonDoublesFilePath         = tablesFolderSuffix + "/key_non_doubles.csv"
	OldKeysFilePath             = tablesFolderSuffix + "/old_keys.csv"
	KeyAliasesFilePath              = tablesFolderSuffix + "/key_aliases.csv"
	ScriptFilePath                = scriptsFolderSuffix + "/entry_actions"
	DblpParentFilePath            = tablesFolderSuffix + "/dblp_parent.csv"
	DblpWaivedFilePath            = tablesFolderSuffix + "/dblp_waived.csv"
	EntryMetadataFilePath         = tablesFolderSuffix + "/entry_metadata.csv"
	ShortenMappingsFilePath       = tablesFolderSuffix + "/shorten_mappings.csv"
	EntryFlagsFilePath            = tablesFolderSuffix + "/entry_flags.csv"
	URLsIgnoreFilePath            = tablesFolderSuffix + "/urls_ignore.csv"
	IgnoreTitlesFilePath          = tablesFolderSuffix + "/ignore_titles.csv"
	BibEntriesFilePath            = tablesFolderSuffix + "/bib_entries.csv"
	EntryValuesFilePath           = tablesFolderSuffix + "/entry_values.csv" // entry_values.go
	FoldersCSVFilePath            = tablesFolderSuffix + "/folders.csv"
	ConfigCSVFilePath             = tablesFolderSuffix + "/config.csv"

	URLsFailedFilePath = "urls_failed.csv"

	DefaultLangIDConfigKey     = "default_langid"
	DefaultLangIDFallback      = "english"
)

// Entry flag values stored in entry_flags.csv / the entry_flags SQLite table.
const (
	EntryFlagNoDBLPChildren = "no_dblp_children"
)

// When dealing with the resolution of ambiguities regarding fields of entries, we also want to treat the type of the entry as a field
// To avoid confusion with normal fields, use "illegal" field names
const (
	EntryTypeField      = "entrytype"
	IgnoreField         = ""
	PreferredAliasField = "preferredalias"
	DBLPField           = "dblp"
	ToAppearField       = "toappear" // until v30.440: the date an entry became "to appear"; now pubstate forthcoming
	// PubStateField is where a publication stands before it is out, in biblatex's terms
	// (Erik, 2026-12-23): submitted (under review), forthcoming (to appear), inpress, …;
	// empty: published. Kept, never exported (pubstate.go).
	PubStateField = "pubstate"
	// BibLaTeXTypeField is the entry's type in biblatex's terms, where it says more than the
	// BibTeX type (Erik, 2026-12-23): a statute is @misc with legislation, a web page @misc
	// with online. Set by harvests (zotero_sync) for biblatex output later; kept, never
	// exported, not inherited.
	BibLaTeXTypeField = "biblatex_entrytype"
	TitleField          = "title"
	GroupsField         = "groups"
	JabrefFileField     = "file"
	LocalURLField       = "local-url"

	FlagLoneProceedingsWaived = "lone-proceedings-waived"
)

// AddRequiredEntryFields marks fields as required (must-not-be-empty) for the given entry type.

// BibLaTeXKeptTypes are the entry types of a bib file that BibTeXEntryMap maps to a BibTeX
// type that says less, with biblatex's name for them: read, they are kept in
// biblatex_entrytype (v30.449; Erik, 2026-12-23), so that harvests collect the semantics for
// biblatex output later. report (techreport) and thesis (mastersthesis) say no more.
var BibLaTeXKeptTypes = map[string]string{
	"online": "online", "website": "online", "webpage": "online", "electronic": "online",
	"patent": "patent", "standard": "standard", "inreference": "inreference",
	"legislation": "legislation", "jurisdiction": "jurisdiction", "legal": "legal", "software": "software",
	"dataset": "dataset", "artwork": "artwork", "audio": "audio", "video": "video", "movie": "movie",
	"music": "music", "letter": "letter", "image": "image", "performance": "performance",
	"review": "review", "commentary": "commentary",
}

// EventFields are biblatex's fields of a conference's event: its title, its place (venue;
// address is the publisher's) and its dates (eventdate, ISO 8601; Erik, 2026-12-23).
var EventFields = []string{"eventtitle", "venue", "eventdate"}

func AddRequiredEntryFields(entry string, fields ...string) {
	if _, exists := BibTeXRequiredEntryFields[entry]; !exists {
		BibTeXRequiredEntryFields[entry] = TStringSetNew()
	}
	for _, field := range fields {
		BibTeXRequiredEntryFields[entry].Set().Add(field)
	}
}

// FieldIsRequiredForEntry reports whether field must not be empty for the given entry type.
func FieldIsRequiredForEntry(entryType, field string) bool {
	return BibTeXRequiredEntryFields[entryType].Set().Contains(field)
}

// Add the allowed fields for an entry, while updating the aggregations of allowed entries and fields.
func AddAllowedEntryFields(entry string, fields ...string) {
	BibTeXAllowedEntries.Add(entry)

	for _, field := range fields {
		BibTeXAllowedFields.Add(field)

		_, exists := BibTeXAllowedEntryFields[entry]
		if !exists {
			BibTeXAllowedEntryFields[entry] = TStringSetNew()
		}
		BibTeXAllowedEntryFields[entry].Set().Add(field)
	}
}

// Add the provided allowed fields to all of the (known so-far) allowed entries
func AddAllowedFields(fields ...string) {
	for entry := range BibTeXAllowedEntries.Elements() {
		AddAllowedEntryFields(entry, fields...)
	}
}

func init() {
	BibTeXDefaultStrings = TStringMap{
		"jan": "January",
		"feb": "February",
		"mar": "March",
		"apr": "April",
		"may": "May",
		"jun": "June",
		"jul": "July",
		"aug": "August",
		"sep": "September",
		"oct": "October",
		"nov": "November",
		"dec": "December",
	}

	BibTeXAllowedEntryFields = map[string]TStringSet{}
	BibTeXRequiredEntryFields = map[string]TStringSet{}

	// Use SAFE options?
	BibTeXAllowedEntries.Initialise()
	BibTeXAllowedFields.Initialise()
	//BibTeXImportFields.Initialise()
	BibTeXBookish.Initialise()
	BibTeXCrossreffer.Initialise()
	BibTeXMustInheritFields.Initialise()
	BibTeXMayInheritFields.Initialise()
	BibTeXInheritableFields.Initialise()

	AddAllowedEntryFields(
		"article", "journal", "volume", "number", "pages", "month", "issn")
	AddAllowedEntryFields(
		"book", "booktitle", "editor", "publisher", "volume", "number", "series", "address",
		"edition", "issn", "isbn")
	AddAllowedEntryFields(
		"inbook", "booktitle", "editor", "chapter", "pages", "publisher", "volume", "number",
		"series", "type", "address", "edition", "issn", "isbn", "crossref")
	AddAllowedEntryFields(
		"incollection", "booktitle", "publisher", "editor", "volume", "number", "series",
		"type", "chapter", "pages", "address", "edition", "issn", "isbn", "crossref")
	AddAllowedEntryFields(
		"inproceedings", "booktitle", "editor", "volume", "number", "series", "pages",
		"address", "organization", "publisher", "issn", "isbn", "crossref")
	AddAllowedEntryFields(
		"manual", "organization", "address", "edition", "issn", "isbn")
	AddAllowedEntryFields(
		"mastersthesis", "school", "type", "address", "issn", "isbn")
	AddAllowedEntryFields(
		"misc", "howpublished", "crossref")
	AddAllowedEntryFields(
		"phdthesis", "school", "type", "address", "issn", "isbn")
	AddAllowedEntryFields(
		"proceedings", "booktitle", "editor", "volume", "number", "series", "address",
		"organization", "publisher", "issn", "isbn")
	AddAllowedEntryFields(
		"techreport", "institution", "type", "number", "address", "issn", "isbn")
	// The event of a conference, as biblatex has it (Erik, 2026-12-23): its title, its place
	// (venue; address is the publisher's) and its dates (eventdate, ISO 8601: 2026-05-19 or
	// 2026-05-19/2026-05-21). Kept on the proceedings, taken by their papers; not written to
	// a bib file until biblatex output.
	AddAllowedEntryFields("proceedings", EventFields...)
	AddAllowedEntryFields("inproceedings", EventFields...)
	AddAllowedEntryFields(
		"unpublished")
	AddAllowedEntryFields(
		"booklet", "howpublished", "address", "issn", "isbn")
	// (*) The above ones are the official ones. It makes sense to allow a config file to add to these.

	// Required fields per entry type (BibTeX standard).
	// A non-empty challenger always wins against an empty value for these fields — they
	// should never be empty and are excluded from the stored-mapping override path.
	AddRequiredEntryFields("article",       "author", TitleField, "journal", "year")
	AddRequiredEntryFields("book",          TitleField, "publisher", "year")
	AddRequiredEntryFields("booklet",       TitleField)
	AddRequiredEntryFields("inbook",        TitleField, "publisher", "year")
	AddRequiredEntryFields("incollection",  "author", TitleField, "booktitle", "publisher", "year")
	AddRequiredEntryFields("inproceedings", "author", TitleField, "booktitle", "year")
	AddRequiredEntryFields("manual",        TitleField)
	AddRequiredEntryFields("mastersthesis", "author", TitleField, "school", "year")
	AddRequiredEntryFields("phdthesis",     "author", TitleField, "school", "year")
	AddRequiredEntryFields("proceedings",   TitleField, "year")
	AddRequiredEntryFields("techreport",    "author", TitleField, "institution", "year")
	AddRequiredEntryFields("unpublished",   "author", TitleField)
	// misc has no required fields.

	AddAllowedFields(
		"month", "year", "note", "doi", "key", "author", TitleField,
		DBLPField, "researchgate", "abstract", "keywords",
		"eprinttype", "eprint", "langid",
		"url", "urldate", "urloriginal", ShortURLField,
		"withdrawn", ToAppearField, PubStateField, BibLaTeXTypeField)

	// Needed for what?? Legacy? Import??
	//BibTeXImportFields.Unite(BibTeXAllowedFields)

	// Jabref
	AddAllowedFields(
		"owner", "creationdate", "modificationdate", "groups", JabrefFileField)

	// BibDesk
	AddAllowedFields(
		LocalURLField,
		"date-added", "date-modified",
		"bdsk-url-1", "bdsk-url-2", "bdsk-url-3", "bdsk-url-4", "bdsk-url-5",
		"bdsk-url-6", "bdsk-url-7", "bdsk-url-8", "bdsk-url-9",
		"bdsk-file-1", "bdsk-file-2", "bdsk-file-3", "bdsk-file-4", "bdsk-file-5",
		"bdsk-file-6", "bdsk-file-7", "bdsk-file-8", "bdsk-file-9")

	AddAllowedFields(
		PreferredAliasField, EntryTypeField)
	// Own fields

	// Refactor ...
	BibTeXBookish.Add("proceedings", "book")
	BibTeXCrossreffer.Add("inproceedings", "incollection", "inbook", "misc")
	BibTeXCrossrefType = TStringMap{}
	// Fill Crossreffer. Target must be Bookish
	BibTeXCrossrefType["inproceedings"] = "proceedings"
	BibTeXCrossrefType["incollection"] = "book"
	BibTeXCrossrefType["inbook"] = "book"
	BibTeXCrossrefType["misc"] = "misc"

	BibTeXMustInheritFields.Add("booktitle", "year", "editor", "publisher", "volume", "number", "series",
		"address", "month", "edition", "issn", "isbn", "address", "type", "organization")
	BibTeXMustInheritFields.Add(EventFields...)
	BibTeXMayInheritFields.Add("doi", "url")
	BibTeXInheritableFields.Unite(BibTeXMustInheritFields).Unite(BibTeXMayInheritFields)
	// Consistency checks:
	// - Target of BibTeXCrossrefType must always be bookish
	// - BibTeXMustInheritFields must be among the fields of bookish entries.

	BibTeXEntryMap = TStringMap{}
	BibTeXEntryMap["conference"] = "inproceedings"
	// (*) The above one is an official alias.
	// The ones below are not, and should be moved to a config file.
	BibTeXEntryMap["softmisc"] = "misc"
	BibTeXEntryMap["online"] = "misc"
	BibTeXEntryMap["website"] = "misc"
	BibTeXEntryMap["webpage"] = "misc"
	BibTeXEntryMap["electronic"] = "misc"
	BibTeXEntryMap["patent"] = "misc"
	BibTeXEntryMap["unpublished"] = "misc"
	BibTeXEntryMap["report"] = "techreport"
	BibTeXEntryMap["standard"] = "book"
	BibTeXEntryMap["thesis"] = "mastersthesis"
	BibTeXEntryMap["inreference"] = "misc"
	// biblatex's types without a BibTeX one (biblatex manual §2.1.2-2.1.3): read as misc, the
	// type kept in biblatex_entrytype (v30.449).
	for _, t := range []string{"legislation", "jurisdiction", "legal", "software", "dataset", "artwork",
		"audio", "video", "movie", "music", "letter", "image", "performance", "review", "commentary"} {
		BibTeXEntryMap[t] = "misc"
	}

	BibTeXFieldMap = TStringMap{}
	// (*) The ones below should all be moved to a config file.
	BibTeXFieldMap["organisation"] = "organization"
	BibTeXFieldMap["institute"] = "institution"
	BibTeXFieldMap["group"] = "groups"
	BibTeXFieldMap["issue"] = "number"
	BibTeXFieldMap["editors"] = "editor"
	BibTeXFieldMap["authors"] = "author"
	BibTeXFieldMap["contributor"] = "author"
	BibTeXFieldMap["contributors"] = "author"
	BibTeXFieldMap["ee"] = "url"
	BibTeXFieldMap["language"] = "langid"

	// Compute field column width: longest non-noise allowed field name, plus 2 spaces gap.
	for _, fields := range BibTeXAllowedEntryFields {
		for _, f := range fields.Set().ElementsSorted() {
			if !bibEditorNoiseFields.Contains(f) && len(f) > BibTeXFieldColumnWidth {
				BibTeXFieldColumnWidth = len(f)
			}
		}
	}
	BibTeXFieldColumnWidth += 2
}
