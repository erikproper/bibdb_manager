/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - bibtex_contributor_von_first
 *
 * The von part of a name in front (Erik, 2026-12-06): 2,162 contributors were stored
 * "Souza, Rodrigo Santos de", "Ven, Rick van de", as some source bib files write them.
 * BibTeX reads the particle there as part of the first name: abbrv.bst printed "R. S. d.
 * Souza", and the last name sorted without it. Stored as BibTeX means it: "de Souza,
 * Rodrigo Santos", "van de Ven, Rick".
 *
 * vonInFront moves the particles at the end of the First part to the front of the Last
 * part. Only known particles (nameParticles) move, and only when First keeps a word of its
 * own; a Last part with a von part already is left as it is. Applied when a contributor is
 * made (lastFirstName), and once to the stored names by -names_last_first (which turns
 * "First Last" names around too); the old name stays a name form.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 06.12.2026
 *
 */

package main

import "strings"

// nameParticles are the words of a von part that may trail a First part.
var nameParticles = map[string]bool{
	"van": true, "von": true, "vom": true, "de": true, "der": true, "den": true, "des": true, "del": true,
	"della": true, "delle": true, "dei": true, "degli": true, "di": true, "da": true, "das": true, "do": true,
	"dos": true, "du": true, "la": true, "le": true, "lo": true, "ter": true, "ten": true, "te": true,
	"zu": true, "zum": true, "zur": true, "het": true, "'t": true, "op": true, "af": true, "av": true,
}

// vonInFront is name ("von Last, First von" or "von Last, Jr, First von") with the particles
// that end its First part moved to the front of its Last part; "" when there are none.
func vonInFront(name string) string {
	parts := splitAtCommas(strings.TrimSpace(name))
	if len(parts) < 2 {
		return ""
	}
	last := len(parts) - 1
	words := bibtexNameWords(strings.TrimSpace(parts[last]))
	k := len(words)
	for k > 1 && nameParticles[words[k-1]] {
		k--
	}
	if k == len(words) || k == 0 {
		return ""
	}
	head := strings.TrimSpace(parts[0])
	if hw := bibtexNameWords(head); len(hw) == 0 || bibtexWordLower(hw[0]) {
		return "" // a von part in front already
	}
	parts[0] = strings.Join(words[k:], " ") + " " + head
	for i := 1; i < last; i++ {
		parts[i] = " " + strings.TrimSpace(parts[i])
	}
	parts[last] = " " + strings.Join(words[:k], " ")
	return strings.Join(parts, ",")
}
