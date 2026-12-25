/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - bibtex_library_resolver
 *
 * This module is concerned with the resolution of conflicting field values
 * Presently, this is mainly needed to deal with the legacy migration.
 * In the future, this will also be crucial when dealing with the integration of double entries and legacy files in particular.
 *
 * Creator: Henderik A. Proper (erikproper@gmail.com)
 *
 * Version of: 06.05.2024
 *
 */

package main

import (
	"database/sql"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// inDblpUpdate is set while doUpsertDblpEntries is running so that per-name
// differences from DBLP are auto-accepted without prompting the user.
var inDblpUpdate bool

func (l *TBibTeXLibrary) ResolveFileReferences(key, otherKey string) string {
	regularFileReference := l.FilesFolder + key + ".pdf"
	otherFileReference := l.FileReferencety(otherKey)

	fqOtherFileReference := l.FilesRoot + otherFileReference
	fqRegularFileReference := l.FilesRoot + regularFileReference

	if regularFileReference != otherFileReference {
		if FileExists(fqOtherFileReference) {
			switch {
			case !FileExists(fqRegularFileReference):
				FileRename(fqOtherFileReference, fqRegularFileReference)
			case sameFileContent(fqOtherFileReference, fqRegularFileReference):
				FileDelete(fqOtherFileReference)
			case l.askPDFChoice(key, fqRegularFileReference, fqOtherFileReference, "", "the merged entry ("+otherKey+")"):
				moveFileToTrash(fqRegularFileReference) // as a stored PDF replaces one (pdf_store.go)
				FileRename(fqOtherFileReference, fqRegularFileReference)
			default:
				moveFileToTrash(fqOtherFileReference)
			}
		}
	}

	if FileExists(fqRegularFileReference) {
		return regularFileReference
	} else {
		return ""
	}
}

func (l *TBibTeXLibrary) ResolveFieldValue(key, challengeKey, field, challengeRaw, currentRaw string) string {
	if field == KeywordsField { // never a question: others than the entry's are a candidate (keywords.go)
		source := sourceFromChallengeKey(challengeKey)
		if source == "" {
			source = "import: " + challengeKey
		}
		return resolveKeywords(key, source, challengeRaw, currentRaw)
	}
	current := l.MapFieldValue(field, l.NormaliseFieldValue(field, currentRaw))
	challenge := l.MapFieldValue(field, l.NormaliseFieldValue(field, challengeRaw))

	if current == challenge {
		return current
	}

	// In subset merge mode the user has explicitly edited this field; skip every
	// auto-resolution path that would silently keep the current value and always
	// present an interactive challenge when the raw texts differ.
	forceInteractive := subsetMergeActive && currentRaw != challengeRaw

	// With contributor_roles active, two author/editor strings are equal when they
	// resolve to the same contributor-ID sequence, even if the name strings differ.
	if !forceInteractive && contributorRolesActive && (field == "author" || field == "editor") {
		if idSeqEqual(
			resolveNamesToIDSeq(l, splitBibNameField(current)),
			resolveNamesToIDSeq(l, splitBibNameField(challenge)),
		) {
			return current
		}
	}

	if field == "crossref" {
		if current == "" {
			return challenge
		}
		if challenge == "" {
			return current
		}
		// A crossref may name its parent by a former key or an alias (e.g. a
		// harvested bib file's key, the preferred alias): the same parent is no
		// conflict (Erik, 2026-11-25: "aveiro2016…" against its own EP key).
		current, challenge = l.entryKeyOf(current), l.entryKeyOf(challenge)
		if current == challenge {
			return current
		}
		// If the two crossrefs are in a parent-child relationship they are
		// definitely different entries — merging them is wrong. The crossref
		// should always point to the parent, so accept the one that is not
		// a child of the other.
		if l.EntryFieldValueity(current, "crossref") == challenge {
			// current is a child of challenge → the library had a wrong (too deep) crossref.
			return challenge
		}
		if l.EntryFieldValueity(challenge, "crossref") == current {
			// challenge is a child of current → keep current (the true parent).
			return current
		}
		// Evidenced-different entries (different DOIs, DBLP keys, etc.) should
		// not be merged; keep the library value.
		if l.EvidenceForBeingDifferentEntries(current, challenge) {
			return current
		}
		sourceEntry := l.EntryString(current, "", "  ")
		targetEntry := l.EntryString(challenge, "", "  ")
		about := TQuestion{Topic: "merge", Key: key,
			Warning: fmt.Sprintf("Different crossrefs (%s, %s) for entries (%s, %s) that you want to merge", current, challenge, key, challengeKey),
			Entries: []TQuestionEntry{l.questionEntryOf("First crossref", current), l.questionEntryOf("Second crossref", challenge)}}
		if l.WarningYesNoQuestionAbout(about, "Shall I merge the crossreferenced entries as well?",
			"Different crossrefs (%s, %s) for entries (%s, %s) that you want to merge.\nFirst crossref:\n%s\nSecond crossref:\n%s",
			current, challenge, key, challengeKey, sourceEntry, targetEntry) {
			return l.MergeEntries(challenge, current)
		}
		return current
	}

	if field == "modificationdate" || field == "creationdate" {
		if current < challenge {
			return current
		}
		return challenge
	}

	// Two access dates: the most recent visit wins, without a question (Erik,
	// 2026-12-07). Both are normalised to YYYY-MM-DD, which orders as strings; a value
	// that is no such date (normalisation could not read it) is still asked.
	isDateOrEmpty := func(s string) bool { return s == "" || IsValidDate(s) }
	if field == "urldate" && !forceInteractive && isDateOrEmpty(current) && isDateOrEmpty(challenge) {
		if challenge > current {
			l.setLineage(key, field, challenge, sourceFromChallengeKey(challengeKey), false)
			return challenge
		}
		return current
	}

	if field == "url" && l.IsRedundantURL(challenge, key) {
		return ""
	}

	if field == "groups" {
		return current + ", " + challenge
	}

	if field == LocalURLField {
		return l.ResolveFileReferences(key, challengeKey)
	}

	// DOIs that differ only in letter case are the same DOI — resolve without prompting.
	// Prefer the DBLP-sourced form; if neither is from DBLP, keep whichever has uppercase
	// letters (the publisher's original form over a lowercased normalisation).
	if field == "doi" && strings.EqualFold(current, challenge) {
		challengeSource := sourceFromChallengeKey(challengeKey)
		currentRec := l.getLineage(key, field)
		if currentRec.Source == "dblp" {
			return current
		}
		if challengeSource == "dblp" {
			l.setLineage(key, field, challenge, "dblp", false)
			return challenge
		}
		if strings.ToLower(current) == current {
			return challenge // current is all-lowercase; challenge has uppercase
		}
		return current
	}

	// For fields that must not be empty for this entry type: a non-empty challenger
	// always wins against an empty current value — before stored-mapping lookups so
	// stale "challenge → empty" mappings cannot suppress the fix.
	if current == "" && FieldIsRequiredForEntry(l.EntryType(key), field) {
		// This fast path used to skip lineage entirely — the exact gap that let a
		// library-to-library merge (source="") silently and permanently leave a
		// filled required field looking identical to "never resolved". Record it
		// like every other resolution outcome does.
		l.setLineage(key, field, challenge, sourceFromChallengeKey(challengeKey), false)
		return challenge
	}

	if l.EntryFieldAliasHasTarget(key, field, current, challenge) {
		return challenge
	} else if !forceInteractive && l.EntryFieldAliasHasTarget(key, field, challenge, current) {
		return current
	}

	// If the normalised forms are equal, there is no genuine content difference —
	// only a representation difference (e.g. "China" vs "{China}" after country
	// normalisation).  Silently adopt the normalised form without prompting.
	// This check comes after the stored-mapping lookups so explicit user decisions
	// (recorded via UpdateEntryFieldAlias) still take precedence.
	if !forceInteractive {
		if normCurrent := l.MapFieldValue(field, l.NormaliseFieldValue(field, currentRaw)); normCurrent == challenge {
			return normCurrent
		}
	}

	// Full title beats a braced series abbreviation (e.g. "{ICDE}") in both directions.
	if field == "booktitle" || field == "title" {
		currentIsAbbrev := len(current) > 0 && current[0] == '{' && len(current)*3 < len(challenge)
		challengeIsAbbrev := len(challenge) > 0 && challenge[0] == '{' && len(challenge)*3 < len(current)
		if currentIsAbbrev {
			l.UpdateEntryFieldAlias(key, field, current, challenge)
			return challenge
		}
		if challengeIsAbbrev {
			l.UpdateEntryFieldAlias(key, field, challenge, current)
			return current
		}
	}

	// Priority-based resolution with lineage tracking.
	challengeSource := sourceFromChallengeKey(challengeKey)
	currentRec := l.getLineage(key, field)
	challengePriority := lineagePriorityOf(challengeSource)
	currentPriority := lineagePriorityOf(currentRec.Source)

	if challengePriority < currentPriority && !subsetMergeActive {
		return current
	}

	// If the user has already deliberately diverged from this source for this field
	// (Edited=true in lineage), check whether the source has since updated its value.
	// When DblpSourceData is set (inside a DBLP merge), the Changed flag is pre-computed
	// and signatures are already written — no reads or writes needed here.
	// For other sources the fallback path reads the signature directly.
	if !subsetMergeActive && currentRec.Edited && currentRec.Source == challengeSource && challengeSource != "" {
		sourceEvolved := false
		if l.DblpSourceData.Changed != nil && challengeSource == "dblp" {
			sourceEvolved = l.DblpSourceData.Changed[field]
		} else {
			storedSig := l.getSourceFieldSignature(key, field, challengeSource)
			if storedSig == "" {
				l.setSourceFieldSignature(key, field, challengeSource, challenge)
			} else {
				sourceEvolved = storedSig != challenge
			}
		}
		if !sourceEvolved {
			return current
		}
		// Source has updated its value; clear the prior divergence decision and re-challenge.
		// current hasn't changed here (the re-challenge below decides the real outcome) —
		// this just invalidates the stale "defended against source" mark.
		l.setLineage(key, field, current, challengeSource, false)
		currentRec.Edited = false
	}

	// Equal or higher priority challenger: compare semantic content.
	if !forceInteractive && TeXStringIndexer(current) == TeXStringIndexer(challenge) {
		// For title/booktitle in library-to-library merges (no external source), brace structure
		// is semantically significant — fall through to the user challenge rather than silently
		// accepting either form.
		if (field == TitleField || field == "booktitle") && !authoritativeSource(challengeSource) {
			// fall through
		} else {
			// Semantically equal but textually different: keep our text, mark as intentionally diverged.
			if challengeSource != "" {
				l.setLineage(key, field, current, challengeSource, true)
				l.setSourceFieldSignature(key, field, challengeSource, challenge)
			}
			return current
		}
	}

	// Semantically different: auto-accept known-authoritative fields, otherwise ask.
	if authoritativeSource(challengeSource) && dblpAutoAcceptFields.Contains(field) {
		l.setLineage(key, field, challengeRaw, challengeSource, false)
		l.setSourceFieldSignature(key, field, challengeSource, challenge)
		return challengeRaw
	}

	// If the challenging preferred alias already resolves to this entry via old_keys,
	// the resolution was already recorded in a prior run — silently keep the current value.
	if field == PreferredAliasField && l.MapEntryKey(challenge) == l.MapEntryKey(key) {
		return current
	}

	// With contributor_roles active, author/editor challenges go straight to
	// per-name breakdown: the comparison model already identified which positions
	// differ, so presenting the full-string y/n/b question is redundant.
	if contributorRolesActive && (field == "author" || field == "editor") {
		// If the challenge is a recorded superseded value for this entry+field, honour the prior
		// decision without re-asking. The strict EntryFieldAliasHasTarget check above
		// can miss this when the stored winner drifted due to name normalisation across
		// runs; checking the map key alone is sufficient.
		if !forceInteractive {
			if fieldMap, hasField := l.EntryFieldSourceToTarget[key][field]; hasField {
				if _, isLoser := fieldMap[challenge]; isLoser {
					return current
				}
			}
		}
		result, quit := l.resolveAuthorBreakdown(key, field, challengeSource, challenge, current)
		if quit {
			gracefulQuit()
		}
		if result != "" {
			l.UpdateEntryFieldAlias(key, field, challenge, result)
			l.setLineage(key, field, result, challengeSource, result != challenge)
			l.setSourceFieldSignature(key, field, challengeSource, challenge)
			return result
		}
		// result == "": name counts differ and breakdown is impossible.
		// Fall through to the full-field y/n challenge so the user can explicitly
		// accept or reject the differently-sized challenger rather than silently
		// keeping current.
	}

	var currentAuthorNames, challengeAuthorNames []string
	canBreakDown := false
	if field == "author" || field == "editor" {
		currentAuthorNames = splitBibNameField(current)
		challengeAuthorNames = splitBibNameField(challenge)
		nC, nCh := len(currentAuthorNames), len(challengeAuthorNames)
		currentEndsWithOthers := nC > 0 && strings.ToLower(currentAuthorNames[nC-1]) == "others"
		challengeEndsWithOthers := nCh > 0 && strings.ToLower(challengeAuthorNames[nCh-1]) == "others"
		canBreakDown = (nC == nCh && nC > 1) || (currentEndsWithOthers && !challengeEndsWithOthers && nCh >= nC)
	}
	singleAuthor := len(currentAuthorNames) == 1 && len(challengeAuthorNames) == 1

	options := TStringSetNew()
	// Editing the value (e) is offered for every challenge (Erik, 2026-11-24): the
	// "e" case below works for any field (with name forms for a single author).
	if field == "author" || field == "editor" {
		if canBreakDown {
			options.Add("y", "n", "b", "e")
		} else {
			options.Add("y", "n", "e")
		}
	} else if field == EntryTypeField || field == "year" || field == "pages" ||
		field == "month" || field == "dblp" || field == "title" || field == "number" || field == "booktitle" {
		options.Add("y", "n", "e")
	} else {
		options.Add("Y", "y", "n", "N", "e")
	}
	// Offer to show the original DBLP entry (via displayContent) when this entry
	// has a DBLP key — lets the user cross-check "Current" vs "Challenger" against
	// what DBLP itself actually says, instead of trusting either rendering blind.
	dblpKey := l.EntryFieldValueity(key, DBLPField)
	if dblpKey != "" {
		options.Add("s", "S")
	}
	// Show lineage+priority alongside the raw values so the user can judge the
	// decision with the same information the priority-based auto-resolution above
	// already had — e.g. "current already has a higher-priority source; overriding
	// it here is a deliberate exception" vs "current has no known source; the
	// challenger is probably safe to accept".
	currentLineageDisplay := lineageSourceDisplay(currentRec.Source)
	if currentRec.Edited {
		currentLineageDisplay += ", edited"
	}
	challengerLineageDisplay := lineageSourceDisplay(challengeSource)
	warning := "For entry %s and field %s:\n" +
		"- Current   : %s\n" +
		"    (lineage: %s)\n" +
		"- Challenger: %s\n" +
		"    (source: %s)\n" +
		"needs to be resolved"
	question := "Challenging entry:\n" + l.challengingEntryString(challengeKey)
	question += "Current entry:\n" + l.EntryString(key, "", "  ")
	question += "Keep the value as is?"
	if options.Contains("Y") {
		question += " (Y/N = for all entries, y/n = this entry only)"
	}
	if canBreakDown {
		question += " (b = break down by name)"
	}
	question += " (e = edit)"
	if dblpKey != "" {
		question += " (s = show original DBLP entry, S = look up another DBLP key)"
	}
	// Record what the source is currently delivering before the user makes a choice.
	// This ensures the signature is populated regardless of which branch is taken.
	if challengeSource != "" {
		l.setSourceFieldSignature(key, field, challengeSource, challenge)
	}
	about := TQuestion{Topic: "field_challenge", Options: []TQuestionOption{{Key: "e", Value: "the value"}}, Key: key, Field: field, Text: "Keep the value as is?",
		Warning: "For entry " + key + " and field " + field + ": needs to be resolved",
		Values: []TQuestionValue{{Role: "current", Value: current, Note: "lineage: " + currentLineageDisplay},
			{Role: "challenger", Value: challenge, Note: "source: " + challengerLineageDisplay}},
		Entries: []TQuestionEntry{l.questionChallengingEntry(challengeKey), l.questionEntryOf("Current entry", key)}}
	var answer string
	for {
		answer = l.WarningQuestionAbout(about, question, options, warning, key, field, current, currentLineageDisplay, challenge, challengerLineageDisplay)
		if answer == "s" {
			l.displayDblpEntry(dblpKey)
			continue
		}
		if answer == "S" {
			l.askAndDisplayDblpEntry(key)
			continue
		}
		break
	}

	switch answer {
	case "y":
		if singleAuthor {
			l.AddNameForm(currentAuthorNames[0], challengeAuthorNames[0])
		}
		// Record challenge→current in superseded_field_values. For PreferredAliasField, do NOT
		// call AddOldKey(challenge, key): challenge may already be an alias of another entry
		// and adding it here would produce a spurious "Ambiguous old key" warning.
		l.UpdateEntryFieldAlias(key, field, challenge, current)
		l.setLineage(key, field, current, challengeSource, true)
		return current
	case "n":
		if singleAuthor {
			l.AddNameForm(challengeAuthorNames[0], currentAuthorNames[0])
		}
		l.UpdateEntryFieldAlias(key, field, current, challenge)
		if field == PreferredAliasField {
			// Demote the old alias to a key alias — old_keys is reserved for former
			// EP-format canonical keys; a preferred alias is a human-readable citation
			// string, exactly what key_aliases is for. Skip silently (rather than via
			// AddKeyAlias's own ambiguity warning) when already claimed by a different
			// entry.
			if ex := l.AliasToKey.GetValue(current); ex == "" || l.MapEntryKey(ex) == l.MapEntryKey(key) {
				l.AddKeyAlias(current, key)
			}
		}
		l.setLineage(key, field, challenge, challengeSource, false)
		return challenge
	case "e":
		edited, _ := l.AskForInput("Enter the resolved value for " + field)
		edited = strings.TrimSpace(edited)
		if edited == "" {
			edited = current
		}
		if singleAuthor {
			l.AddNameForm(edited, currentAuthorNames[0])
			l.AddNameForm(edited, challengeAuthorNames[0])
		}
		l.UpdateEntryFieldAlias(key, field, challenge, edited)
		l.UpdateEntryFieldAlias(key, field, current, edited)
		l.setLineage(key, field, edited, challengeSource, true)
		return edited
	case "b":
		result, quit := l.resolveAuthorBreakdown(key, field, challengeSource, challenge, current)
		if quit {
			gracefulQuit()
		}
		if result != "" {
			l.UpdateEntryFieldAlias(key, field, challenge, result)
			l.setLineage(key, field, result, challengeSource, result != challenge)
			return result
		}
		// Breakdown was not possible — fall through to a plain y/n re-ask.
		// (current, challenge order matches the primary question above — a pre-existing
		// swap here previously showed challenge in the "Current" slot and vice versa.)
		ynOptions := TStringSetNew()
		ynOptions.Add("y", "n")
		answer = l.WarningQuestionAbout(about, question, ynOptions, warning, key, field, current, currentLineageDisplay, challenge, challengerLineageDisplay)
		if answer == "n" {
			l.UpdateEntryFieldAlias(key, field, current, challenge)
			l.setLineage(key, field, challenge, challengeSource, false)
			return challenge
		}
		l.UpdateEntryFieldAlias(key, field, challenge, current)
		l.setLineage(key, field, current, challengeSource, true)
		return current
	case "Y":
		l.UpdateGenericFieldAlias(field, challenge, current)
		l.setLineage(key, field, current, challengeSource, true)
		return current
	case "N":
		l.UpdateGenericFieldAlias(field, current, challenge)
		if field == PreferredAliasField {
			// See the matching comment in case "n" above.
			if ex := l.AliasToKey.GetValue(current); ex == "" || l.MapEntryKey(ex) == l.MapEntryKey(key) {
				l.AddKeyAlias(current, key)
			}
		}
		l.setLineage(key, field, challenge, challengeSource, false)
		return challenge
	}

	return current
}

// contributorORCID returns the ORCID for name. Checks the in-memory contributor table
// first (O(1)); on a file-store hit the result is written back to both in-memory and
// the DB so subsequent lookups for the same contributor are free.
func (l *TBibTeXLibrary) contributorORCID(name string) string {
	if id, ok := l.NameToContributorID[name]; ok {
		if c := l.ContributorByID[id]; c != nil {
			if c.ORCID != "" {
				return c.ORCID
			}
			orcid := resolveNameToORCID(name)
			if orcid != "" {
				c.ORCID = orcid
				upsertContributorORCIDToDB(id, orcid, true)
			}
			return orcid
		}
	}
	return resolveNameToORCID(name)
}

// autoResolveByORCIDSide answers the name question when exactly one of the two names
// has an ORCID, both have the same surname, and the given names fit (v30.39: "Linda
// J." / "Linda E." Campbell passed on the surname alone, and the global answer merged
// the two contributors): the name with the ORCID wins, globally
// (as Y or N would; ORCID wins, Erik 2026-11-22, from his answers in the triage of
// 30.31's first run). Different surnames are still asked: an entry-only answer
// records the names as different people, and a global one may be wrong.
func (l *TBibTeXLibrary) autoResolveByORCIDSide(key, field, currentName, challengerName string) (string, bool) {
	currentORCID := l.contributorORCID(currentName)
	challengerORCID := l.contributorORCID(challengerName)
	if (currentORCID == "") == (challengerORCID == "") || !sameSurname(currentName, challengerName) ||
		!givenNamesFit(currentName, challengerName) {
		return "", false
	}
	winner, loser, orcid := currentName, challengerName, currentORCID
	if challengerORCID != "" {
		winner, loser, orcid = challengerName, currentName, challengerORCID
	}
	// A winner's name that several people share says not which of them it is, and a loser
	// that is a known person is not the winner: asked ("Lin" fits "Ling" as a prefix).
	if len(l.contributorsNamed(winner)) > 1 || l.knownPersonByName(winner, loser) != "" {
		return "", false
	}
	l.AddNameForm(winner, loser)
	l.orcidSideAutoResolves = append(l.orcidSideAutoResolves,
		fmt.Sprintf("%s %s: %s [%s] over %s", key, field, winner, orcid, loser))
	return winner, true
}

// sameSurname reports whether two names (either order) have the same surname,
// ignoring case and braces, also when one surname is a part of the other's
// ("Navarro-Arribas" / "Navarro").
func sameSurname(a, b string) bool {
	sa, sb := nameSurname(a), nameSurname(b)
	if sa == "" || sb == "" {
		return false
	}
	if sa == sb {
		return true
	}
	parts := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == ' ' })
	}
	return slices.Contains(parts(sa), sb) || slices.Contains(parts(sb), sa)
}

// givenNamesFit reports whether the given names of a and b can be one person's: in
// order, each pair is equal, or one is a prefix of the other ("Ken" / "Kenneth",
// "Zh." / "Zhuldyz", an initial), ignoring case, dots, hyphens and parentheticals; a
// name may have more given names than the other ("Jerry Zeyu" / "Jerry").
func givenNamesFit(a, b string) bool {
	ga, gb := givenNameTokens(a), givenNameTokens(b)
	for i := 0; i < len(ga) && i < len(gb); i++ {
		if !strings.HasPrefix(ga[i], gb[i]) && !strings.HasPrefix(gb[i], ga[i]) {
			return false
		}
	}
	return true
}

// givenNameTokens returns the given names of a BibTeX name, in lower case, without
// braces, dots, hyphens and parentheticals ("(Nancy)").
func givenNameTokens(name string) []string {
	name = strings.TrimSpace(name)
	var given string
	if parts := strings.Split(name, ", "); len(parts) >= 2 && !(len(parts) == 2 && isNameGeneration(parts[1])) {
		given = parts[len(parts)-1] // "Last, First" or "Last, Jr., First"
	} else {
		if len(parts) == 2 {
			name = parts[0] // "First Last, Jr."
		}
		fields := splitOnUnbracedSpaces(name)
		for len(fields) > 1 && isNameGeneration(fields[len(fields)-1]) {
			fields = fields[:len(fields)-1]
		}
		if len(fields) > 1 {
			given = strings.Join(fields[:len(fields)-1], " ")
		}
	}
	given = strings.NewReplacer("{", "", "}", "", ".", " ", "-", "").Replace(strings.ToLower(given))
	var tokens []string
	for _, t := range strings.Fields(given) {
		if strings.HasPrefix(t, "(") || strings.HasSuffix(t, ")") {
			continue
		}
		tokens = append(tokens, t)
	}
	return tokens
}

// nameSurname is the surname of a BibTeX name, in lower case without braces: the
// part before the comma ("Wimmer, Maria A."), else the last word, or the last
// braced group ("Luis {Quesada Torres}"). A generation at the end ("James L.
// Parrish Jr.", "James L. Parrish, Jr.") is not the surname.
func nameSurname(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndex(name, ", "); i >= 0 && isNameGeneration(name[i+2:]) && strings.Count(name, ", ") == 1 {
		name = name[:i] // natural order with ", Jr."
	} else if i := strings.Index(name, ", "); i >= 0 {
		return plainSurname(name[:i])
	}
	if strings.HasSuffix(name, "}") {
		if i := strings.LastIndex(name, " {"); i >= 0 {
			return plainSurname(name[i+1:])
		}
		return plainSurname(name)
	}
	fields := strings.Fields(name)
	for len(fields) > 1 && isNameGeneration(fields[len(fields)-1]) {
		fields = fields[:len(fields)-1]
	}
	if len(fields) == 0 {
		return ""
	}
	return plainSurname(fields[len(fields)-1])
}

// plainSurname is s in lower case without braces.
func plainSurname(s string) string {
	return strings.ToLower(strings.NewReplacer("{", "", "}", "").Replace(s))
}

// namesLookLikeTwoPeople says why two names may be two people (their surnames differ;
// their contributors have different DBLP person keys), or "".
func (l *TBibTeXLibrary) namesLookLikeTwoPeople(a, b string) string {
	if !sameSurname(a, b) {
		return "the surnames differ"
	}
	dblp := func(name string) string {
		id := l.NameToContributorID[name]
		if id == "" {
			return ""
		}
		var key sql.NullString
		bibQueryRow(`SELECT dblp_key FROM contributors WHERE id = ?`, id).Scan(&key) //nolint:errcheck
		return key.String
	}
	if da, db := dblp(a), dblp(b); da != "" && db != "" && da != db {
		return "they have different DBLP person keys (" + da + ", " + db + ")"
	}
	return ""
}

// knownPersonByName describes the person other names, when that person is known (has an
// ORCID or a DBLP key) and kept is not one of their names: taking other as a form of
// kept would hand their entries to kept's contributor. "" when there is no such person.
// (Erik, 2026-12-16: "Liu, Lin", a slip in a harvested file for "Liu, Ling", kept
// everywhere, gave two Lin Lius' 89 positions to Ling Liu, who has neither.)
func (l *TBibTeXLibrary) knownPersonByName(kept, other string) string {
	keptIDs := l.contributorsNamed(kept)
	var known []string
	for _, id := range l.contributorsNamed(other) {
		c := l.ContributorByID[id]
		if c == nil || (c.ORCID == "" && c.DblpKey == "") || slices.Contains(keptIDs, id) {
			continue
		}
		what := "ORCID " + c.ORCID
		if c.ORCID == "" {
			what = "DBLP " + c.DblpKey
		}
		known = append(known, what)
	}
	if len(known) == 0 {
		return ""
	}
	return other + " is the name of a known person (" + strings.Join(known, "; ") + ")"
}

// contributorsNamed returns every contributor that has name as its name or a form.
func (l *TBibTeXLibrary) contributorsNamed(name string) []string {
	ids := slices.Clone(l.AmbiguousNameToContributorIDs[name])
	if id, ok := resolveNameToContributorID(l, name); ok && !slices.Contains(ids, id) {
		ids = append(ids, id)
	}
	return ids
}

// isNameGeneration reports whether word is a generation suffix (Jr., Sr., II, …).
func isNameGeneration(word string) bool {
	switch strings.ToLower(strings.TrimSuffix(strings.TrimSpace(word), ".")) {
	case "jr", "sr", "ii", "iii", "iv":
		return true
	}
	return false
}

// resolveNamePair interactively resolves a single differing name position in an
// author/editor field. currentName is the library's current form; challengerName is the
// incoming challenger form. namePos and nameTotal give position context for display.
//
// Returns:
//
//	resultName — canonical name to use at this position (currentName when quit or skipped)
//	quit       — user pressed q; caller should abort its enclosing loop
//	mapped     — a name form was recorded (triage may retire the superseded_field_values row;
//	             breakdown uses the new resultName)
//
// Y/N create a global name form; y/n are entry-specific (no mapping).
// The "d" (different people) case records (currentName, challengerName) in non_double_contributor_names,
// and also in non_double_contributors when contributor IDs are available for both names.
// It returns (currentName, false, false): no mapping, no quit, keep the current name.
func (l *TBibTeXLibrary) resolveNamePair(key, field string, namePos, nameTotal, diffIdx, diffTotal int, currentName, challengerName string) (resultName string, quit bool, mapped bool) {
	currentORCID := l.contributorORCID(currentName)
	challengerORCID := l.contributorORCID(challengerName)

	// A name in another script never replaces one in Latin letters, and is not asked about.
	if challengerInOtherScript(currentName, challengerName) {
		same := currentORCID != "" && currentORCID == challengerORCID
		if same {
			l.AddNameForm(currentName, challengerName)
		}
		return currentName, false, same
	}

	// When both ORCIDs are known, auto-resolve without prompting.
	if currentORCID != "" && challengerORCID != "" {
		if currentORCID == challengerORCID {
			l.orcidAutoResolveSameCount++
			l.AddNameForm(currentName, challengerName)
			return currentName, false, true
		}
		l.orcidAutoResolveDiffCount++
		return challengerName, false, false
	}

	// During DBLP update the challenger is the DBLP-authoritative name form.
	// Accept it and record the canonical mapping so future runs skip the question.
	if inDblpUpdate {
		// Not for a name of another known person: then for this entry only.
		if l.knownPersonByName(challengerName, currentName) != "" {
			return challengerName, false, false
		}
		l.dblpNameFormAutoAccepts = append(l.dblpNameFormAutoAccepts,
			fmt.Sprintf("Auto-accepted DBLP name form %q for %s (mapping from %q)", challengerName, key, currentName))
		l.AddNameForm(challengerName, currentName)
		return challengerName, false, true
	}

	if result, ok := l.autoResolveByORCIDSide(key, field, currentName, challengerName); ok {
		return result, false, true
	}

	currentDisplay := currentName
	if currentORCID != "" {
		currentDisplay += " [" + currentORCID + "]"
	}
	challengerDisplay := challengerName
	if challengerORCID != "" {
		challengerDisplay += " [" + challengerORCID + "]"
	}

	about := TQuestion{Topic: "name_pair", Options: []TQuestionOption{{Key: "e", Value: "the canonical name"}}, Key: key, Field: field,
		Warning: fmt.Sprintf("Name %d of %d (difference %d of %d) for entry %s field %s", namePos, nameTotal, diffIdx, diffTotal, key, field),
		Values:  []TQuestionValue{{Role: "current", Value: currentDisplay}, {Role: "challenger", Value: challengerDisplay}}}
	answer := l.WarningQuestionOrderedAbout(about,
		"Keep current name? (Y/N = everywhere, y/n = this entry only, e = edit canonical name, d = different people)",
		[]string{"N", "Y", "n", "y", "e", "d", "q"},
		"Name %d of %d (difference %d of %d) for entry %s field %s:\n- Current:    %s\n- Challenger: %s",
		namePos, nameTotal, diffIdx, diffTotal, key, field, currentDisplay, challengerDisplay)
	// Everywhere for two names that look like two people asks again (Erik, 2026-12-08:
	// "Take everywhere" for Shapiro, Carl / Shannon, Claude Elwood made Shapiro a form of
	// Shannon in every entry), as does one that would take the name of a known person;
	// not confirmed: for this entry only.
	if (answer == "Y" || answer == "N") && !l.QuitWasRequested() {
		kept, other := currentName, challengerName
		if answer == "N" {
			kept, other = challengerName, currentName
		}
		why := l.knownPersonByName(kept, other)
		if why == "" {
			why = l.namesLookLikeTwoPeople(currentName, challengerName)
		}
		if why != "" {
			check := TQuestion{Confirm: true, Key: key, Field: field,
				Warning: fmt.Sprintf("These may be two people: %s. Everywhere means: %s is taken as a form of %s, in every entry.", why, other, kept),
				Values:  []TQuestionValue{{Role: "current", Value: currentDisplay}, {Role: "challenger", Value: challengerDisplay}}}
			if !l.WarningYesNoQuestionAbout(check, fmt.Sprintf("Take %s as a form of %s everywhere (y = everywhere, n = this entry only)", other, kept), "") {
				if l.QuitWasRequested() {
					return currentName, true, false
				}
				answer = strings.ToLower(answer)
			}
		}
	}
	switch answer {
	case "Y":
		// Global: map challenger → current.
		l.AddNameForm(currentName, challengerName)
		return currentName, false, true
	case "y":
		// Entry-only: keep current name for this entry, no mapping recorded.
		return currentName, false, false
	case "N":
		// Global: map current → challenger.
		l.AddNameForm(challengerName, currentName)
		return challengerName, false, true
	case "n":
		// Entry-only: use challenger name for this entry, no mapping recorded.
		return challengerName, false, false
	case "e":
		canonical, err := l.AskForInput("Enter canonical name")
		if err == nil && canonical != "" {
			// The name of another known person does not become a form of the typed one.
			mapped := false
			for _, name := range []string{currentName, challengerName} {
				if l.knownPersonByName(canonical, name) == "" {
					l.AddNameForm(canonical, name)
					mapped = true
				}
			}
			return canonical, false, mapped
		}
		return currentName, false, false
	case "d":
		addNonDoubleContributorNamePair(l, currentName, challengerName)
		if idA, okA := l.NameToContributorID[currentName]; okA {
			if idB, okB := l.NameToContributorID[challengerName]; okB {
				addNonDoubleContributorPair(idA, idB)
			}
		}
		return currentName, false, false
	case "q":
		return currentName, true, false
	}
	return currentName, false, false
}

// dblpSamePerson reports whether the DBLP person at position (1-based) of the
// entry being merged is the contributor already at that position, so the names
// need no resolving: the contributor identity decision (ARCHITECTURE.md 7.6) for
// DBLP's name there picks the contributor in place, on evidence (not as the
// fallback for an ambiguous name), and not as a different person with the same
// name. Names that differ only in order ("Jin Li" vs "Li, Jin") are the same too.
// Anything else is left to resolveNamePair.
func (l *TBibTeXLibrary) dblpSamePerson(key, role string, position, names int, current, challenger string) bool {
	if sameNameOtherOrder(current, challenger) {
		return true
	}
	inPlace := contributorInPlace(key, role, position)
	if inPlace == "" {
		return false
	}
	ev := l.positionEvidence(key, role, position, names, challenger)
	d := l.decideContributor(ev)
	return d.ContributorID == inPlace && d.Rule != identityAmbiguous && !d.NewPerson
}

// sameNamesOtherOrder reports whether two name lists hold the same people in another
// order: each challenger name pairs off with one current name that is the same text,
// the same contributor, or has the same surname and fitting given names. Lists in the
// same order (or of different lengths) are not.
func (l *TBibTeXLibrary) sameNamesOtherOrder(current, challenger []string) bool {
	if len(current) != len(challenger) || len(current) < 2 {
		return false
	}
	inOrder := true
	for i := range current {
		inOrder = inOrder && current[i] == challenger[i]
	}
	if inOrder {
		return false
	}
	onePerson := func(a, b string) bool {
		if a == b {
			return true
		}
		if contributorRolesActive {
			aID, aOK := resolveNameToContributorID(l, a)
			bID, bOK := resolveNameToContributorID(l, b)
			if aOK && bOK && aID == bID {
				return true
			}
		}
		return sameSurname(a, b) && givenNamesFit(a, b)
	}
	used := make([]bool, len(current))
	moved := false
	for i, ch := range challenger {
		found := -1
		if !used[i] && onePerson(current[i], ch) { // in place first
			found = i
		}
		for j := 0; found < 0 && j < len(current); j++ {
			if !used[j] && onePerson(current[j], ch) {
				found = j
			}
		}
		if found < 0 {
			return false
		}
		used[found] = true
		moved = moved || found != i
	}
	return moved
}

// sameNameOtherOrder reports whether a and b are the same name, one as "Last, First"
// and the other as "First Last".
func sameNameOtherOrder(a, b string) bool {
	return swapBibTeXNameFormat(a) == b || swapBibTeXNameFormat(b) == a
}

// resolveAuthorBreakdown interactively resolves per-name differences in an author/editor
// challenge using resolveNamePair for each differing position. Returns the resolved author
// string (or "" when breakdown is impossible due to different name counts), and a quit bool
// that is true when the user pressed q — the caller must not record any alias in that case.
func (l *TBibTeXLibrary) resolveAuthorBreakdown(key, field, challengeSource, challenge, current string) (string, bool) {
	challengeNames := splitBibNameField(challenge)
	currentNames := splitBibNameField(current)
	nCurrent := len(currentNames)
	nChallenge := len(challengeNames)

	currentEndsWithOthers := nCurrent > 0 && strings.ToLower(currentNames[nCurrent-1]) == "others"
	challengeEndsWithOthers := nChallenge > 0 && strings.ToLower(challengeNames[nChallenge-1]) == "others"
	othersExpansion := currentEndsWithOthers && !challengeEndsWithOthers && nChallenge >= nCurrent

	if nChallenge != nCurrent && !othersExpansion {
		l.Warning("Cannot break down %s %s by name: challenger has %d name(s), current has %d — presenting full-field challenge.",
			key, field, nChallenge, nCurrent)
		return "", false
	}

	// Record what the source delivered for each contributor position, regardless of
	// what the user ultimately chooses. This populates source_contributor_signatures
	// for future per-position suppression.
	if challengeSource != "" {
		for i, name := range challengeNames {
			l.setSourceContributorSignature(key, field, i+1, challengeSource, name)
		}
	}

	// When expanding "others", only compare the concrete prefix (positions before "others").
	prefixLen := nCurrent
	if othersExpansion {
		prefixLen = nCurrent - 1
	}

	// The same people in another order (a harvested file listing the editors otherwise):
	// no name differs, so the current list stays, order and all. Compared by position,
	// each name would face another person, and a known form ("Frank, U.") would take
	// that position: Bednar became Frank (ECIS 2018) at every sync of the harvest.
	if !othersExpansion && l.sameNamesOtherOrder(currentNames, challengeNames) {
		return current, false
	}

	var diffPositions []int
	for i := 0; i < prefixLen; i++ {
		same := challengeNames[i] == currentNames[i]
		if !same && contributorRolesActive {
			cID, cOK := resolveNameToContributorID(l, currentNames[i])
			chID, chOK := resolveNameToContributorID(l, challengeNames[i])
			same = cOK && chOK && cID == chID
		}
		if !same && challengeSource == "dblp" && contributorRolesActive {
			same = l.dblpSamePerson(key, field, i+1, nChallenge, currentNames[i], challengeNames[i])
		}
		if !same {
			diffPositions = append(diffPositions, i)
		}
	}
	if len(diffPositions) == 0 && !othersExpansion {
		return current, false
	}

	resultNames := make([]string, prefixLen)
	copy(resultNames, currentNames[:prefixLen])

	for diffIdx, i := range diffPositions {
		resultName, quit, _ := l.resolveNamePair(key, field, i+1, nChallenge, diffIdx+1, len(diffPositions), currentNames[i], challengeNames[i])
		resultNames[i] = resultName
		if quit {
			return "", true
		}
	}

	if othersExpansion {
		tail := strings.Join(challengeNames[prefixLen:], " and ")
		tailLC := strings.ToLower(strings.TrimSpace(tail))
		// All common spellings of "et al." are BibTeX-style synonyms for "others".
		if tailLC == "et al." || tailLC == "et al" || tailLC == "et.al." || tailLC == "etal" || tailLC == "others" {
			resultNames = append(resultNames, "others")
		} else if l.WarningYesNoQuestion(
			"Replace 'others' with: "+tail,
			"For entry %s field %s — challenger provides %d additional name(s): %s",
			key, field, nChallenge-prefixLen, tail) {
			resultNames = append(resultNames, challengeNames[prefixLen:]...)
		} else {
			resultNames = append(resultNames, "others")
		}
	}

	return strings.Join(resultNames, " and "), false
}

func (l *TBibTeXLibrary) MaybeResolveFieldValue(key, challengeKey, field, challenge, current string) string {
	if field == "url" && l.IsRedundantURL(challenge, key) {
		return ""
	}

	if current == "" {
		if challenge == "" {
			return ""
		}
		// Removed by hand: it stays removed (Erik, 2026-12-16: the editor DBLP gives a
		// multi-author book came back at each DBLP update).
		if l.fieldRemovedByHand(key, field) {
			return ""
		}
		challengeSource := sourceFromChallengeKey(challengeKey)
		if authoritativeSource(challengeSource) {
			// Known-authoritative external source filling an empty field: accept silently.
			l.setLineage(key, field, challenge, challengeSource, false)
			l.setSourceFieldSignature(key, field, challengeSource, challenge)
			return challenge
		}
		// Library-to-library merge adding a value to an empty field: ask.
		return l.ResolveFieldValue(key, challengeKey, field, challenge, current)
	}

	if challenge == "" {
		// A known-authoritative source asserting empty is allowed to clear the field.
		challengeSource := sourceFromChallengeKey(challengeKey)
		if authoritativeSource(challengeSource) && dblpKnownFields.Contains(field) {
			// Value="" here is meaningful and load-bearing, not a no-op: it's how a
			// source's confirmed-empty verdict is distinguished from "never resolved"
			// (e.g. by MergeEntries' empty-target priority check).
			l.setLineage(key, field, "", challengeSource, false)
			l.setSourceFieldSignature(key, field, challengeSource, "")
			return ""
		}
		// An absent field in the challenger means "unknown" — it carries no evidence
		// that the current value is wrong. Silently preserve the current value.
		return current
	}

	return l.ResolveFieldValue(key, challengeKey, field, challenge, current)
}

// challengingEntryString shows the entry a challenge comes from: a library entry,
// or (a "DBLP:<key>" challenge) the DBLP record from the local store with its DBLP
// key, so the challenge can be judged in its context (Erik, 2026-11-24; before,
// a DBLP challenger showed nothing here).
// questionChallengingEntry is the challenging entry of a field challenge as shown
// with the question: a library entry, or a DBLP entry ("DBLP:<key>") from the store.
func (l *TBibTeXLibrary) questionChallengingEntry(challengeKey string) TQuestionEntry {
	if q := l.questionEntryOf("Challenging entry", challengeKey); q.Type != "" {
		return q
	}
	if dblpKey, ok := strings.CutPrefix(challengeKey, "DBLP:"); ok {
		if e := dblpEntryFromStore(dblpKey); e != nil {
			fields := map[string]string{DBLPField: dblpKey}
			for f, v := range e.Fields {
				fields[f] = v
			}
			q := questionEntryOfFields("Challenging entry", challengeKey, fields)
			q.Type = e.Fields[EntryTypeField]
			return q
		}
	}
	return TQuestionEntry{Role: "Challenging entry", Key: challengeKey}
}

func (l *TBibTeXLibrary) challengingEntryString(challengeKey string) string {
	if s := l.EntryString(challengeKey, "", "  "); s != "" {
		return s
	}
	dblpKey, ok := strings.CutPrefix(challengeKey, "DBLP:")
	if !ok {
		return ""
	}
	e := dblpEntryFromStore(dblpKey)
	if e == nil {
		return ""
	}
	fields := make([]string, 0, len(e.Fields))
	width := 0
	for f := range e.Fields {
		if f != EntryTypeField {
			fields = append(fields, f)
			if len(f) > width {
				width = len(f)
			}
		}
	}
	if _, has := e.Fields[DBLPField]; !has {
		fields = append(fields, DBLPField)
		e.Fields[DBLPField] = dblpKey
	}
	if len(DBLPField) > width {
		width = len(DBLPField)
	}
	sort.Strings(fields)
	var b strings.Builder
	fmt.Fprintf(&b, "  @%s{%s,\n", e.Fields[EntryTypeField], challengeKey)
	for _, f := range fields {
		fmt.Fprintf(&b, "     %-*s = {%s},\n", width, f, e.Fields[f])
	}
	b.WriteString("  }\n")
	return b.String()
}
