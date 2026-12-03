package main

import "testing"

// TestProceedingsTitles: locations left out and words abbreviated (proceedings_titles.go),
// on booktitles of the FWF-ISF bib file.
func TestProceedingsTitles(t *testing.T) {
	l := &TBibTeXLibrary{}
	l.StateAliasToCanonical = TStringMap{"Quebec": "Quebec", "{LA}": "Louisiana", "Hawaii": "Hawaii", "{PA}": "Pennsylvania"}
	l.BooktitleCountryAliasToCanonical = TStringMap{}
	for _, c := range []string{"Greece", "Brazil", "Portugal", "Canada", "{USA}", "Singapore", "Spain", "Germany", "Sweden", "{UK}", "The Netherlands", "France", "Australia"} {
		l.BooktitleCountryAliasToCanonical[c] = c
	}
	p := &TProceedingsTitles{abbreviations: map[string]string{}, locations: map[string]bool{"virtual event": true}}
	for _, a := range defaultTitleAbbreviations {
		p.abbreviations[a[0]] = a[1]
	}
	for in, want := range map[string]string{
		"Conceptual Modeling -- 45th International Conference, {ER} 2026, St. {John's}, {NL}, Canada, October 5-8, 2026, Proceedings": "Conceptual Model. -- 45th Intl Conf., {ER} 2026, October 5-8, 2026, Proc.",
		"34th {USENIX} Security Symposium, {USENIX} Security 2025, Pittsburgh, {PA}, {USA}, August 13-15, 2025":                        "34th {USENIX} Secur. Symp., {USENIX} Secur. 2025, August 13-15, 2025",
		"59th Hawaii International Conference on System Sciences, {HICSS} 2026, Hyatt Regency Maui, Hawaii, {USA}, January 6-9, 2026":   "59th Hawaii Intl Conf. on Syst. Sci., {HICSS} 2026, January 6-9, 2026",
		"Proceedings of the 2023 Conference on Empirical Methods in Natural Language Processing, {EMNLP} 2023, Singapore, December 6-10, 2023": "Proc. of the 2023 Conf. on Empirical Methods in Nat. Lang. Process., {EMNLP} 2023, December 6-10, 2023",
		"Formal Ontology in Information Systems -- {Proceedings} of the 13th International Conference ({FOIS} 2023), Sherbrooke, Quebec, Canada, July 17-20, 2013": "Form. Ontol. in Inf. Syst. -- {Proc.} of the 13th Intl Conf. ({FOIS} 2023), July 17-20, 2013",
		"{FAccT} '21: 2021 {ACM} Conference on Fairness, Accountability, and Transparency, Virtual Event / Toronto, Canada, March 3-10, 2021": "{FAccT} '21: 2021 {ACM} Conf. on Fairness, Accountability, and Transparency, March 3-10, 2021",
		"Advances in Conceptual Modeling -- {ER} 2025 Workshops, {FCM}, and {QUAMES}, Poitiers, France, October 20-23, 2025, Proceedings":   "Adv. in Conceptual Model. -- {ER} 2025 Wksps., {FCM}, and {QUAMES}, October 20-23, 2025, Proc.",
		"Business Process Management Workshops -- {BPM} 2022 International Workshops, M{\\\"u}nster, Germany, September 11-16, 2022, Revised Selected Papers": "Bus. Process Manag. Wksps. -- {BPM} 2022 Intl Wksps., September 11-16, 2022, Rev. Sel. Pap.",
		"Proceedings of the Forum at Practice of Enterprise Modeling 2022 ({PoEM-Forum} 2022) co-located with {PoEM} 2022, London, {UK}, November 23-25, 2022": "Proc. of the Forum at Pract. of Enterp. Model. 2022 ({PoEM-Forum} 2022) co-located with {PoEM} 2022, November 23-25, 2022",
		"Business Process Management Forum -- {BPM} 2023 Forum, Utrecht, The Netherlands, September 11-15, 2023, Proceedings": "Bus. Process Manag. Forum -- {BPM} 2023 Forum, September 11-15, 2023, Proc.",
		"Advances -- {LLM4Modeling} Workshop, The Eleventh Conference": "Adv. -- {LLM4Modeling} Wksp., The 11th Conf.",
		"30th {USENIX} Security Symposium, {USENIX} Security 2021, August 11-13, 2021": "30th {USENIX} Secur. Symp., {USENIX} Secur. 2021, August 11-13, 2021",
	} {
		if got := p.shorten(l, in); got != want {
			t.Errorf("\n in   %s\n got  %s\n want %s", in, got, want)
		}
	}
	if !isProceedingsTitle("inproceedings", "booktitle") || isProceedingsTitle("incollection", "booktitle") || !isProceedingsTitle("proceedings", "title") {
		t.Error("isProceedingsTitle")
	}
}
