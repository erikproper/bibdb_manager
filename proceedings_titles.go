/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_get
 *   - proceedings_titles
 *
 * Shorter proceedings titles in bib files (Erik, 2026-12-03). With the sync option
 * "shorten_proceeding_titles" on (follow mode), the booktitle of an @inproceedings, and the
 * title and booktitle of a @proceedings, is written:
 * - without its location: a country (Country names in titles), with the state or province
 *   before it (State names, or a braced code such as {QC}) and the city before that
 *   ("…, ER 2026, St. {John's}, {NL}, Canada, October 5-8, 2026" → "…, ER 2026, October
 *   5-8, 2026"), and any whole part listed in Locations in titles ("Virtual Event"). The
 *   parts are those between commas outside braces; the rest is joined again with ", ",
 *   so the commas stay balanced. A city is only taken when it looks like one: no digits,
 *   at most four words, each capitalised (but for de, la, am, upon, ...), none of them a
 *   word of Title abbreviations ("Workshops", "Proceedings");
 * - with its words abbreviated as in Title abbreviations ("International" → "Intl",
 *   "Conference" → "Conf."); whole words only, a capitalised word or its lower-case form.
 * Both tables can be edited in the Tables tab. The library itself keeps the full title.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 03.12.2026
 *
 */

package main

import (
	"strings"
	"time"
	"unicode"
)

// defaultTitleAbbreviations seed Title abbreviations: mostly the ISO 4 (LTWA) forms, with
// a full stop where the word is cut short ("Conf."), none where letters are left out
// inside ("Intl", "Natl"), as Erik's example "International" → "Intl".
var defaultTitleAbbreviations = [][2]string{
	{"Advanced", "Adv."}, {"Advances", "Adv."}, {"Analysis", "Anal."}, {"Annual", "Annu."},
	{"Application", "Appl."}, {"Applications", "Appl."}, {"Applied", "Appl."},
	{"Artificial", "Artif."}, {"Association", "Assoc."}, {"Automation", "Autom."},
	{"Business", "Bus."}, {"Communication", "Commun."}, {"Communications", "Commun."},
	{"Computation", "Comput."}, {"Computational", "Comput."}, {"Computer", "Comput."},
	{"Computers", "Comput."}, {"Computing", "Comput."}, {"Conference", "Conf."},
	{"Conferences", "Conf."}, {"Cooperative", "Coop."}, {"Department", "Dept"},
	{"Design", "Des."}, {"Development", "Dev."}, {"Distributed", "Distrib."},
	{"Economics", "Econ."}, {"Education", "Educ."},
	{"Electronic", "Electron."}, {"Engineering", "Eng."}, {"Enterprise", "Enterp."},
	{"Environment", "Environ."}, {"Environments", "Environ."}, {"European", "Eur."},
	{"Evaluation", "Eval."}, {"Experimental", "Exp."}, {"Federation", "Fed."},
	{"First", "1st"}, {"Second", "2nd"}, {"Third", "3rd"}, {"Fourth", "4th"}, {"Fifth", "5th"},
	{"Sixth", "6th"}, {"Seventh", "7th"}, {"Eighth", "8th"}, {"Ninth", "9th"}, {"Tenth", "10th"},
	{"Eleventh", "11th"}, {"Twelfth", "12th"}, {"Thirteenth", "13th"}, {"Fourteenth", "14th"},
	{"Fifteenth", "15th"}, {"Sixteenth", "16th"}, {"Seventeenth", "17th"}, {"Eighteenth", "18th"},
	{"Nineteenth", "19th"}, {"Twentieth", "20th"},
	{"Formal", "Form."}, {"Foundations", "Found."}, {"Fundamental", "Fundam."},
	{"Government", "Gov."}, {"Human", "Hum."}, {"Industrial", "Ind."},
	{"Informatics", "Inform."}, {"Information", "Inf."}, {"Institute", "Inst."},
	{"Integrated", "Integr."}, {"Integration", "Integr."}, {"Intelligence", "Intell."},
	{"Intelligent", "Intell."}, {"Interaction", "Interact."}, {"International", "Intl"},
	{"Journal", "J."}, {"Knowledge", "Knowl."}, {"Language", "Lang."}, {"Languages", "Lang."},
	{"Laboratory", "Lab."}, {"Management", "Manag."}, {"Mathematical", "Math."},
	{"Mathematics", "Math."}, {"Mechanisms", "Mech."}, {"Modeling", "Model."},
	{"Modelling", "Model."}, {"National", "Natl"}, {"Natural", "Nat."}, {"Network", "Netw."},
	{"Networking", "Netw."}, {"Networks", "Netw."}, {"Ontologies", "Ontol."},
	{"Ontology", "Ontol."}, {"Organisation", "Organ."}, {"Organization", "Organ."},
	{"Organizational", "Organ."}, {"Papers", "Pap."},
	{"Practice", "Pract."}, {"Principles", "Princ."}, {"Proceedings", "Proc."},
	{"Processing", "Process."}, {"Programming", "Program."}, {"Quality", "Qual."},
	{"Reasoning", "Reason."}, {"Requirements", "Requir."}, {"Research", "Res."},
	{"Revised", "Rev."}, {"Science", "Sci."}, {"Sciences", "Sci."}, {"Scientific", "Sci."},
	{"Security", "Secur."}, {"Selected", "Sel."}, {"Semantic", "Semant."},
	{"Service", "Serv."}, {"Services", "Serv."}, {"Simulation", "Simul."},
	{"Society", "Soc."}, {"Software", "Softw."}, {"Statistical", "Stat."},
	{"Symposium", "Symp."}, {"Symposia", "Symp."}, {"System", "Syst."}, {"Systems", "Syst."},
	{"Technical", "Tech."}, {"Technologies", "Technol."}, {"Technology", "Technol."},
	{"Theoretical", "Theor."}, {"Transactions", "Trans."}, {"University", "Univ."},
	{"Workshop", "Wksp."}, {"Workshops", "Wksps."},
}

// defaultTitleLocations seed Locations in titles: whole parts of a title that are a
// location of their own.
var defaultTitleLocations = []string{"Virtual Event", "Virtual Conference", "Online Event", "Online", "Virtual", "Hybrid Event"}

// ensureProceedingsTitleTablesExist makes Title abbreviations and Locations in titles,
// filled with the defaults when they are made (a table emptied later stays empty).
func ensureProceedingsTitleTablesExist() {
	if !tableExists("title_abbreviations") {
		tryCreateTableIfNeeded(`
			CREATE TABLE IF NOT EXISTS title_abbreviations (
			  word         TEXT PRIMARY KEY,
			  abbreviation TEXT NOT NULL
			);`)
		for _, p := range defaultTitleAbbreviations {
			if p[0] != p[1] {
				bibExec(`INSERT OR IGNORE INTO title_abbreviations VALUES (?, ?)`, p[0], p[1]) //nolint:errcheck
			}
		}
	}
	if !tableExists("title_locations") {
		tryCreateTableIfNeeded(`
			CREATE TABLE IF NOT EXISTS title_locations (
			  location TEXT PRIMARY KEY
			);`)
		for _, l := range defaultTitleLocations {
			bibExec(`INSERT OR IGNORE INTO title_locations VALUES (?)`, l) //nolint:errcheck
		}
	}
}

// tableExists tells whether the library database has table name.
func tableExists(name string) bool {
	var n int
	return db != nil && db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n) == nil && n > 0
}

// TProceedingsTitles is what shortening a proceedings title uses.
type TProceedingsTitles struct {
	abbreviations map[string]string // word → its abbreviation
	locations     map[string]bool   // whole parts that are a location
}

// loadProceedingsTitles reads the two tables.
func loadProceedingsTitles() *TProceedingsTitles {
	p := &TProceedingsTitles{abbreviations: map[string]string{}, locations: map[string]bool{}}
	if rows, err := bibQuery(`SELECT word, abbreviation FROM title_abbreviations`); err == nil {
		for rows.Next() {
			var w, a string
			if rows.Scan(&w, &a) == nil && w != "" {
				p.abbreviations[w] = a
			}
		}
		rows.Close()
	}
	if rows, err := bibQuery(`SELECT location FROM title_locations`); err == nil {
		for rows.Next() {
			var l string
			if rows.Scan(&l) == nil && l != "" {
				p.locations[strings.ToLower(l)] = true
			}
		}
		rows.Close()
	}
	return p
}

// shorten is value without its location, its words abbreviated.
func (p *TProceedingsTitles) shorten(l *TBibTeXLibrary, value string) string {
	return p.abbreviate(p.withoutLocation(l, value))
}

// titleParts splits value at its commas outside braces, each part trimmed.
func titleParts(value string) []string {
	var parts []string
	depth, start := 0, 0
	for i, r := range value {
		switch r {
		case '{':
			depth++
		case '}':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(value[start:i]))
				start = i + 1
			}
		}
	}
	return append(parts, strings.TrimSpace(value[start:]))
}

// placeParticles are the lower-case words a place name may have.
var placeParticles = map[string]bool{"de": true, "la": true, "le": true, "les": true, "am": true, "an": true,
	"del": true, "della": true, "di": true, "da": true, "do": true, "dos": true, "en": true, "sur": true,
	"upon": true, "im": true, "y": true}

// placeWords are the words of s with their braces and accent commands taken out.
func placeWords(s string) []string {
	plain := texToText(s)
	return strings.FieldsFunc(plain, func(r rune) bool { return !unicode.IsLetter(r) && r != '\'' && r != '.' && r != '-' })
}

// placeLike tells whether part looks like the name of a city (see the head of the file).
func (p *TProceedingsTitles) placeLike(part string) bool {
	if part == "" || strings.ContainsAny(part, "0123456789") {
		return false
	}
	words := placeWords(part)
	if len(words) == 0 || len(words) > 4 {
		return false
	}
	for _, w := range words {
		w = strings.Trim(w, "'.-")
		if w == "" {
			continue
		}
		if _, isWord := p.abbreviations[w]; isWord {
			return false
		}
		if r := []rune(w)[0]; unicode.IsLower(r) && !placeParticles[w] {
			return false
		}
	}
	return true
}

// isState tells whether part is a state or province: a known one, or a braced code of two
// or three capitals ({QC}).
func isState(l *TBibTeXLibrary, part string) bool {
	if _, ok := l.StateAliasToCanonical[part]; ok {
		return true
	}
	if len(part) >= 4 && len(part) <= 5 && part[0] == '{' && part[len(part)-1] == '}' {
		for _, r := range part[1 : len(part)-1] {
			if r < 'A' || r > 'Z' {
				return false
			}
		}
		return true
	}
	return false
}

// withoutLocation is value without its location parts (see the head of the file).
func (p *TProceedingsTitles) withoutLocation(l *TBibTeXLibrary, value string) string {
	parts := titleParts(value)
	if len(parts) < 2 {
		return value
	}
	drop := make([]bool, len(parts))
	for i, part := range parts {
		if i == 0 {
			continue // the title itself
		}
		if p.locations[strings.ToLower(part)] {
			drop[i] = true
			continue
		}
		if _, country := l.BooktitleCountryAliasToCanonical[part]; !country {
			continue
		}
		drop[i] = true
		j := i - 1
		if j > 0 && !drop[j] && isState(l, parts[j]) {
			drop[j] = true
			j--
		}
		if j > 0 && !drop[j] && p.placeLike(parts[j]) {
			drop[j] = true
		}
	}
	var kept []string
	for i, part := range parts {
		if !drop[i] && part != "" {
			kept = append(kept, part)
		}
	}
	if len(kept) == len(parts) {
		return value
	}
	return strings.Join(kept, ", ")
}

// abbreviate is value with its words abbreviated (Title abbreviations).
func (p *TProceedingsTitles) abbreviate(value string) string {
	if len(p.abbreviations) == 0 {
		return value
	}
	var b strings.Builder
	rs := []rune(value)
	for i := 0; i < len(rs); {
		if !unicode.IsLetter(rs[i]) { // a TeX command (\emph, \"u) stays as it is
			j := i
			if rs[i] == '\\' {
				for j = i + 1; j < len(rs) && unicode.IsLetter(rs[j]); j++ {
				}
				if j == i+1 {
					j++
				}
			} else {
				j++
			}
			b.WriteString(string(rs[i:j]))
			i = j
			continue
		}
		j := i
		for j < len(rs) && unicode.IsLetter(rs[j]) {
			j++
		}
		if (i > 0 && unicode.IsDigit(rs[i-1])) || (j < len(rs) && unicode.IsDigit(rs[j])) {
			b.WriteString(string(rs[i:j])) // part of a name such as LLM4Modeling
			i = j
			continue
		}
		word := string(rs[i:j])
		a, ok := p.abbreviations[word]
		if !ok {
			if up := capitalised(word); up != word {
				if a, ok = p.abbreviations[up]; ok {
					a = strings.ToLower(a)
				}
			}
		}
		if !ok {
			a = word
		} else if strings.HasSuffix(a, ".") && j < len(rs) && rs[j] == '.' {
			a = strings.TrimSuffix(a, ".") // "Proceedings." → "Proc.", not "Proc.."
		}
		b.WriteString(a)
		i = j
	}
	return b.String()
}

// capitalised is a lower-case word with its first letter in upper case ("" otherwise: it
// is not all lower case).
func capitalised(word string) string {
	if word != strings.ToLower(word) {
		return word
	}
	rs := []rune(word)
	rs[0] = unicode.ToUpper(rs[0])
	return string(rs)
}

// isProceedingsTitle tells whether field of an entry of type entryType is a proceedings
// title: the booktitle of an @inproceedings (not of a chapter in a book), the title and
// booktitle of a @proceedings (DBLP gives it both).
func isProceedingsTitle(entryType, field string) bool {
	switch field {
	case "booktitle":
		return entryType == "inproceedings" || entryType == "conference" || entryType == "proceedings"
	case "title":
		return entryType == "proceedings"
	}
	return false
}

// allCountryNames are the countries (and a few territories conferences are held in), in
// English, as written in DBLP's titles.
var allCountryNames = []string{"Afghanistan", "Albania", "Algeria", "Andorra", "Angola", "Antigua and Barbuda",
	"Argentina", "Armenia", "Australia", "Austria", "Azerbaijan", "Bahamas", "Bahrain", "Bangladesh", "Barbados",
	"Belarus", "Belgium", "Belize", "Benin", "Bhutan", "Bolivia", "Bosnia and Herzegovina", "Botswana", "Brazil",
	"Brunei", "Bulgaria", "Burkina Faso", "Burundi", "Cambodia", "Cameroon", "Canada", "Cape Verde",
	"Central African Republic", "Chad", "Chile", "China", "Colombia", "Comoros", "Congo", "Costa Rica",
	"Croatia", "Cuba", "Cyprus", "Czech Republic", "Czechia", "Denmark", "Djibouti", "Dominica",
	"Dominican Republic", "Ecuador", "Egypt", "El Salvador", "Equatorial Guinea", "Eritrea", "Estonia",
	"Eswatini", "Ethiopia", "Fiji", "Finland", "France", "Gabon", "Gambia", "Georgia", "Germany", "Ghana",
	"Greece", "Grenada", "Guatemala", "Guinea", "Guinea-Bissau", "Guyana", "Haiti", "Honduras", "Hong Kong",
	"Hungary", "Iceland", "India", "Indonesia", "Iran", "Iraq", "Ireland", "Israel", "Italy", "Ivory Coast",
	"Jamaica", "Japan", "Jordan", "Kazakhstan", "Kenya", "Kiribati", "Kosovo", "Kuwait", "Kyrgyzstan", "Laos",
	"Latvia", "Lebanon", "Lesotho", "Liberia", "Libya", "Liechtenstein", "Lithuania", "Luxembourg", "Macau",
	"Macao", "Madagascar", "Malawi", "Malaysia", "Maldives", "Mali", "Malta", "Marshall Islands", "Mauritania",
	"Mauritius", "Mexico", "Micronesia", "Moldova", "Monaco", "Mongolia", "Montenegro", "Morocco", "Mozambique",
	"Myanmar", "Namibia", "Nauru", "Nepal", "The Netherlands", "Netherlands", "New Zealand", "Nicaragua",
	"Niger", "Nigeria", "North Korea", "North Macedonia", "Macedonia", "Norway", "Oman", "Pakistan", "Palau",
	"Palestine", "Panama", "Papua New Guinea", "Paraguay", "Peru", "Philippines", "The Philippines", "Poland",
	"Portugal", "Puerto Rico", "Qatar", "Romania", "Russia", "Russian Federation", "Rwanda",
	"Saint Kitts and Nevis", "Saint Lucia", "Samoa", "San Marino", "Saudi Arabia", "Senegal", "Serbia",
	"Seychelles", "Sierra Leone", "Singapore", "Slovakia", "Slovenia", "Solomon Islands", "Somalia",
	"South Africa", "South Korea", "Korea", "Republic of Korea", "South Sudan", "Spain", "Sri Lanka", "Sudan",
	"Suriname", "Sweden", "Switzerland", "Syria", "Taiwan", "Tajikistan", "Tanzania", "Thailand",
	"Timor-Leste", "Togo", "Tonga", "Trinidad and Tobago", "Tunisia", "Turkey", "T{\\\"u}rkiye", "Turkmenistan",
	"Tuvalu", "Uganda", "Ukraine", "United Arab Emirates", "{UAE}", "UAE", "United Kingdom", "{UK}", "UK",
	"United States", "{USA}", "USA", "Uruguay", "Uzbekistan", "Vanuatu", "Vatican City", "Venezuela",
	"Vietnam", "Viet Nam", "Yemen", "Zambia", "Zimbabwe"}

// completeBooktitleCountryNames adds the countries Country names in titles lacked
// (Iceland, Rwanda, the Dominican Republic: a location in a booktitle was not seen), once
// (v30.299): each as itself, unless the table has the name already.
func completeBooktitleCountryNames() {
	const done = "booktitle_countries_completed"
	if GetConfig(done, "") != "" {
		return
	}
	added := 0
	for _, c := range allCountryNames {
		if res, err := db.Exec(`INSERT OR IGNORE INTO booktitle_country_names (alias, canonical) VALUES (?, ?)`, c, c); err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				added++
			}
		}
	}
	if added > 0 {
		setTableDate("booktitle_country_names", time.Now().UnixMicro())
	}
	SetConfig(done, "1")
}
