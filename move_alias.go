/*
 *
 * Module:    bibdb_manager
 * Component:
 * - library
 *   - move_alias
 *
 * -move_alias <alias> <key> [preferred]: a key alias of one entry becomes one of another,
 * and with preferred its preferred alias (claude-code-ise, Erik 2026-12-20: royce1970managing
 * named the 1987 reprint, and is to name Royce's 1970 original). The preferred alias of
 * the entry it leaves is not moved: that entry gets another one first. Papers that cite
 * the alias keep their entry: their .keys file holds its global key.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 21.12.2026
 *
 */

package main

import "strings"

// doMoveAlias is -move_alias.
func doMoveAlias(alias, key string, preferred bool) {
	if !openLibraryToUpdate() {
		return
	}
	alias = strings.TrimSpace(alias)
	to := resolveUserKey(key)
	entry := Library.buildEntry(to)
	if !entry.Exists() {
		messagef("move_alias: no entry %s; not moved.\n", key)
		return
	}
	if old := Library.OldKeys.Get(alias); old != "" {
		messagef("move_alias: %s is an old key of %s (of an entry merged into it); not moved.\n", alias, old)
		return
	}
	from := ""
	if k := Library.AliasToKey.GetValue(alias); k != "" {
		from = Library.MapEntryKey(k)
	}
	if from != "" && from != to {
		if Library.buildEntry(from).FieldValue(PreferredAliasField) == alias {
			messagef("move_alias: %s is the preferred alias of %s: give it another one first; not moved.\n", alias, from)
			return
		}
		Library.AliasToKey.Set(alias, to)
		Library.Progress("  Alias %s: from %s to %s", alias, from, to)
	} else if from == "" {
		Library.AddKeyAlias(alias, to)
	}
	if preferred && entry.FieldValue(PreferredAliasField) != alias {
		if !validPreferredKeyAlias.MatchString(alias) {
			messagef(ErrorSetPreferredAliasInvalidFormat+"\n", alias)
			return
		}
		Library.setPreferredAlias(entry, alias)
	}
	doAllChecks(to)
}
