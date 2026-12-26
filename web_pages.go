package main

// The templates of the web UI (web_ui.go): the page ("shell", with its style
// and script) and the fragments it fetches. Look and feel after Home Assistant
// (Erik, 2026-11-22): a coloured top bar, cards on a light (or dark)
// background, clear status colours. Plain JavaScript in the page, no build step
// (the only build stays `go install .`).

const webPages = `
{{define "shell"}}<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Library}} — bibdb</title>
<link rel="icon" type="image/svg+xml" href="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 32 32'%3E%3Crect width='32' height='32' rx='7' fill='%2303a9f4'/%3E%3Cpath d='M5 9.5c3.5-1.8 7.5-1.6 10.4 1.2v14c-2.9-2.6-6.9-2.8-10.4-1.2z' fill='%23fff'/%3E%3Cpath d='M27 9.5c-3.5-1.8-7.5-1.6-10.4 1.2v14c2.9-2.6 6.9-2.8 10.4-1.2z' fill='%23fff'/%3E%3Cpath d='M8 13.5h4.5M8 16.5h4.5M8 19.5h4.5M19.5 13.5H24M19.5 16.5H24M19.5 19.5H24' stroke='%2303a9f4' stroke-width='1.2' stroke-linecap='round'/%3E%3C/svg%3E">
<style>
/* Colours, one meaning each (Erik, 2026-11-24), from the settings' "colours" (light, dark):
   blue (primary, chosen) the interface itself and active filters; green (ok) fine / in
   place; amber (warn) pending, not final yet; red (busy: the LEDs; danger) busy changing
   data, or a dangerous action; orange (edit, editbg) editing. */
:root { {{.ColoursLight}}
  --shadow: 0 2px 2px rgba(0,0,0,.14), 0 1px 5px rgba(0,0,0,.12);
}
@media (prefers-color-scheme: dark) {
  :root { {{.ColoursDark}} --shadow: 0 2px 2px rgba(0,0,0,.5); color-scheme: dark; /* native controls dark too */ }
}
* { box-sizing: border-box; }
[hidden] { display: none !important; }
html, body { overflow: hidden; }
html, body { height: 100%; }
body { margin: 0; background: var(--bg); color: var(--text); display: flex; flex-direction: column;
       font: 15px/1.45 -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; }
header { position: relative; z-index: 11; /* above a pop-up's overlay: the tabs stay at hand */ background: var(--primary); color: var(--primary-text); padding: 0 16px; flex: none;
         display: flex; align-items: last baseline; gap: 24px; min-height: 56px; } /* tabs at the bottom, the title on their baseline */
header .logo { width: 32px; height: 32px; flex: none; align-self: center; margin-right: -12px; border-radius: 7px;
               box-shadow: 0 0 0 1.5px rgba(255,255,255,.7); }
header .title { font-size: 20px; font-weight: 400; white-space: nowrap; }
header .ver { font-size: 12px; line-height: 12px; opacity: .75; white-space: nowrap; align-self: center; height: 32px; /* as high as the logo: its top in line with it */
              width: 0; margin-right: -24px; position: relative; top: -2px; } /* no room of its own: above the title, which starts at the same place */
header .lukani { width: 32px; height: 32px; flex: none; align-self: center; margin-left: -8px; border-radius: 7px; /* a tile as .logo, with Lukani's own dark blue */
                 box-sizing: border-box; padding: 3px; background: linear-gradient(#2A2F5B, #171A38); box-shadow: 0 0 0 1.5px rgba(255,255,255,.7); }
header .lukani.off { filter: grayscale(1); opacity: .45; } /* not connected to Lukani */
header .conn { margin-left: auto; font-size: 13px; } /* pushes Lukani's logo to the far right */
header .led { display: inline-block; margin: 0 0 0 7px; vertical-align: 0; width: 9px; height: 9px; border-radius: 50%; flex: none; background: var(--ok);
              box-shadow: 0 0 0 2px rgba(255,255,255,.6); }
header .led.busy { background: var(--busy); animation: ledpulse 1s ease-in-out infinite alternate; }
@keyframes ledpulse { from { opacity: 1; } to { opacity: .45; } }
.tabs { display: flex; flex-wrap: wrap; gap: 2px 4px; min-width: 0; padding-top: 4px; } /* a second line when the first is full */
.tabs button { background: transparent; color: var(--primary-text); border: 0; border-radius: 8px 8px 0 0;
               padding: 8px 18px; font-size: 14px; cursor: pointer; opacity: .85; white-space: nowrap; flex: none; }
.tabs button:hover { opacity: 1; background: rgba(255,255,255,.15); }
.tabs button.active { background: var(--bg); color: var(--text); opacity: 1; }
.tabs button.tabdrop { box-shadow: inset 3px 0 0 var(--primary-text); }
main { flex: 1; min-height: 0; }
.panel { height: 100%; overflow: auto; padding: 16px; }
.panel.fill { display: flex; flex-direction: column; overflow: hidden; }
.narrow { max-width: 1100px; margin: 0 auto; }
.cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 16px; }
.card { background: var(--card); border-radius: 12px; box-shadow: var(--shadow); padding: 16px; margin-bottom: 16px; }
.card h2 { margin: 0 0 12px; font-size: 16px; font-weight: 500; }
.state { display: flex; align-items: center; gap: 12px; }
.dot { width: 14px; height: 14px; border-radius: 50%; flex: none; }
.dot.ok { background: var(--ok); } .dot.warn { background: var(--warn); } .dot.busy { background: var(--busy); }
.muted { color: var(--muted); }
table.list { width: 100%; border-collapse: collapse; }
table.list td, table.list th { text-align: left; padding: 6px 8px; border-bottom: 1px solid var(--border); vertical-align: top; }
table.list th { color: var(--muted); font-weight: 500; }
td.num, table.list td.num { text-align: right; font-variant-numeric: tabular-nums; } /* table.list td is more specific than td.num */
/* The Statistics tab's two cards: the same columns (name, number, a task's button). */
table.statgrid { table-layout: fixed; width: 100%; }
table.statgrid col.n { width: 110px; }
table.statgrid col.b { width: 240px; }
table.statgrid td:last-child { padding-left: 16px; }
td.field { color: var(--muted); width: 160px; white-space: nowrap; }
td.year { width: 4em; color: var(--muted); }
a { color: var(--primary); }
input[type=search] { width: 100%; padding: 8px 12px; font: inherit; font-size: 13px; border: 1px solid var(--border); /* as the list and the lines around it */
                     border-radius: 8px; background: var(--card); color: var(--text); }
button.action { background: var(--primary); color: var(--primary-text); border: 0; border-radius: 8px;
                padding: 8px 16px; font-size: 14px; cursor: pointer; }
button.action.danger { background: var(--danger); }
button.action.due { background: var(--warn); color: #000; } /* running it makes sense again (tasks_due.go) */
a.deadlink { color: var(--bad, #c62828); text-decoration: line-through dotted; } /* a dead URL or unregistered DOI (url_check.go, doi_check.go) */
.llms { position: fixed; z-index: 30; min-width: 240px; max-width: calc(100vw - 16px); background: var(--card); color: var(--text); border: 2px solid var(--popup); border-radius: 8px; padding: 6px; box-shadow: 0 4px 16px rgba(0,0,0,.3); font-size: 14px; }
.llms > div { padding: 6px 10px; }
.llms button { display: block; width: 100%; text-align: left; background: none; border: 0; border-radius: 6px; padding: 7px 10px; color: inherit; font: inherit; cursor: pointer; }
.llms button:hover, .llms button:focus { background: var(--hover); outline: none; }
.llms button:disabled { opacity: .5; cursor: default; background: none; }
.llms button span { display: block; font-size: 12px; color: var(--muted); }
button.action:disabled, button.plain:disabled { opacity: .45; cursor: default; }
button.plain { background: transparent; color: var(--primary); border: 1px solid var(--border); border-radius: 8px;
               padding: 4px 12px; font-size: 13px; cursor: pointer; }
.chip { display: inline-block; padding: 2px 10px; border-radius: 12px; border: 1px solid var(--border);
        margin: 0 6px 6px 0; font-size: 13px; }
.chip button.chipx { border: 0; background: none; padding: 0 0 0 5px; margin: 0; cursor: pointer; color: var(--muted); font-size: 13px; line-height: 1; }
.chip button.chipx:hover { color: var(--text); }
/* An entry's groups: in one, as in the Groups tab (the chosen colour); taken out, transparent. */
.chip.gchip { background: var(--chosen); border-color: var(--chosen); color: #fff; }
.chip.gchip button.chipx { color: rgba(255,255,255,.75); }
.chip.gchip button.chipx:hover { color: #fff; }
.chip.gchip.off { background: transparent; border-color: var(--border); color: var(--text); }
.chip.gchip.off button.chipx { color: var(--muted); }
.chip.gchip.off button.chipx:hover { color: var(--text); }
.key { font-family: ui-monospace, Menlo, monospace; font-size: 13px; }
.ref { line-height: 1.5; }
.bib { font-family: ui-monospace, Menlo, monospace; font-size: 13px; }
.bib table { margin-left: 2ch; width: calc(100% - 2ch); border-collapse: collapse; }
.bib td { padding: 1px 4px; vertical-align: top; }
.bib td.field { width: 14ch; }
.bib td.eq { width: 1ch; color: var(--muted); }
.line { display: flex; align-items: center; gap: 8px; margin: 0 0 12px; flex-wrap: wrap; }
.line .label { color: var(--muted); min-width: 4.5em; }
/* An entry's pop-up: its edit and plugin boxes, labels in a column of their own, the values
   wrapping under each other (Erik, 2026-12-23). One label width for all boxes, so they align. */
.egrid { display: grid; grid-template-columns: 10em 1fr; column-gap: 12px; row-gap: 8px; align-items: start; }
.egrid > .label { color: var(--muted); padding-top: 5px; }
.egrid > .val { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; min-width: 0; }
.egrid > .val.more { grid-column: 2; }
.egrid > .sep { grid-column: 1 / -1; border-top: 1px solid var(--border); margin: 2px 0; }
.card.ref .refpdf { display: flex; gap: 8px; align-items: center; margin-top: 8px; }
button.pdf { display: inline-flex; align-items: center; gap: 6px; background: transparent; color: var(--primary);
             border: 1px solid var(--border); border-radius: 8px; padding: 4px 10px; cursor: pointer; font-size: 14px; }

/* Search */
/* The tick boxes: the first level with the top of the highlighted search box, and between them
   and that box a bar, in the middle, as high as they are (Erik, 2026-12-16). */
input[type=search]:focus { outline: 2px solid var(--primary); }
.searchtop { flex: none; display: flex; gap: 21px; }
.searchtop .searchleft { flex: 1; min-width: 0; }
.searchtop .ticks { flex: none; align-self: flex-start; position: relative; display: flex; flex-direction: column; gap: 7px;
                    font-size: 13px; margin: -2px 0 8px; } /* -2px: the highlight */
.searchtop .ticks::before { content: ""; position: absolute; left: -11px; top: -2px; bottom: -2px; width: 3px; background: var(--muted); opacity: .45; } /* the middle up to the highlight; 2px longer at both ends: else it looks shorter than the boxes */
.searchtop .ticks label { display: flex; align-items: center; gap: 6px; height: 14px; line-height: 14px; white-space: nowrap; cursor: pointer; }
.searchtop .ticks input { width: 14px; height: 14px; margin: 0; }
.searchbar { flex: none; display: flex; gap: 12px; align-items: center; margin-bottom: 14px; }
.searchbar input { flex: 1; }
select.groupadd { font-size: 13px; padding: 3px 6px; border: 1px solid var(--border); border-radius: 8px;
                  background: var(--card); color: var(--primary); max-width: 220px; }
.groupchip { display: inline-flex; align-items: center; gap: 4px; background: var(--chosen); color: #fff; border-radius: 14px;
             padding: 2px 4px 2px 10px; font-size: 13px; white-space: nowrap; }
.groupchip .n { opacity: .75; }
.tabs button .tabx { margin-left: 8px; opacity: .7; padding: 0 2px; border-radius: 4px; }
.tabs button .tabx:hover { opacity: 1; background: rgba(0,0,0,.15); }
.tabs button.seltab { font-style: italic; }
.actbtns { display: flex; flex-wrap: wrap; gap: 6px; } /* under their group's heading, as on the Tables tab */
.tablehelp { margin: 4px 0 10px; padding: 8px 12px; border-left: 3px solid var(--chosen); background: var(--card); border-radius: 4px; font-size: 13.5px; line-height: 1.45; }
.selbar { flex: none; display: flex; gap: 10px; align-items: center; margin-bottom: 14px; /* as below the filter */ font-size: 13px; flex-wrap: wrap; }
.selbar button.action, .editbar button.action { padding: 4px 12px; font-size: 13px; } /* the size of the other small buttons */
.selbar .selmsg { color: var(--muted); }
button.toggle { border: 1px solid var(--border); background: var(--card); color: var(--text); border-radius: 14px;
                padding: 2px 10px; font-size: 13px; cursor: pointer; white-space: nowrap; }
button.toggle.on { background: var(--chosen); border-color: var(--chosen); color: #fff; }
button.toggle.on.stale { background: var(--warn); border-color: var(--warn); color: #000; } /* pending: the list is behind */
.tick { display: inline-block; width: 16px; height: 16px; border: 1.5px solid var(--muted); border-radius: 4px;
        vertical-align: middle; cursor: pointer; margin-right: 4px; text-align: center; line-height: 13px; font-size: 12px; color: transparent; }
.rolepick { font-size: 13px; font-weight: 400; margin-left: 14px; color: var(--muted); cursor: pointer; }
.tabs button.edittab { color: #ffe0b2; }
.tabs button.edittab.active { background: var(--editbg); color: var(--edit); }
.editbar { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; margin-bottom: 12px; padding: 8px 12px;
           border-radius: 10px; background: var(--editbg); border-left: 4px solid var(--edit); }
.editbar .edmsg { color: var(--muted); }
table.edit { width: 100%; border-collapse: collapse; }
table.edit td { padding: 4px 6px; vertical-align: top; border-bottom: 1px solid var(--border); }
table.edit td.field { width: 150px; color: var(--muted); font-family: ui-monospace, Menlo, monospace; font-size: 13px; padding-top: 9px; }
table.edit tr.removed { display: none; }
table.edit tr.changed td.field { color: var(--edit); font-weight: 600; }
table.edit textarea, table.edit select { width: 100%; font: 13px/1.4 ui-monospace, Menlo, monospace; padding: 5px 7px; resize: vertical;
           border: 1px solid var(--border); border-radius: 6px; background: var(--card); color: var(--text); }
table.edit tr.misfit td.field { color: var(--warn); }
table.edit .nofit { font-family: system-ui, sans-serif; font-size: 12px; font-weight: 400; }
table.edit .out { font-size: 12px; color: var(--muted); margin-top: 2px; }
pre.edout { white-space: pre-wrap; font: 12px/1.4 ui-monospace, Menlo, monospace; margin: 8px 0 0; color: var(--muted); }
.selpick { display: inline-flex; align-items: center; gap: 2px; margin-right: 14px; cursor: pointer; font-size: 14px; }
.tick.on { background: var(--ok); border-color: var(--ok); color: #fff; }        /* selected: in place */
.tick.kept { background: var(--warn); border-color: var(--warn); color: #000; }   /* unselected, old local key kept until Save: pending */
.groupchip button { background: transparent; border: 0; color: #fff; cursor: pointer; font-size: 14px; padding: 0 4px; line-height: 1; }
.searchinfo > *:not(.hint) { white-space: nowrap; flex: none; }
.searchinfo { flex: none; display: flex; flex-wrap: wrap; gap: 8px 12px; align-items: center; margin-bottom: 8px; font-size: 13px; }
.searchinfo .hint { flex: 1 1 260px; }
.gridbox { flex: 1; min-height: 0; overflow: auto; background: var(--card); border-radius: 12px; box-shadow: var(--shadow); }
table.grid { border-collapse: separate; border-spacing: 0; table-layout: fixed; font-size: 13px; }
table.grid th, table.grid td { white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
                               padding: 4px 8px; border-bottom: 1px solid var(--border); text-align: left; }
table.grid th { position: sticky; top: 0; background: var(--card); z-index: 1; color: var(--muted); font-weight: 500;
                cursor: pointer; user-select: none; border-right: 1px solid var(--border); }
table.grid th.drop { box-shadow: inset 3px 0 0 var(--primary); }
table.grid th .grip { position: absolute; top: 0; right: -3px; width: 7px; height: 100%; cursor: col-resize; z-index: 2; }
table.grid tbody tr:hover { background: var(--hover); }
table.grid tbody tr.dropping { outline: 2px dashed var(--primary); outline-offset: -2px; background: var(--hover); }
#mbody.dropping { outline: 2px dashed var(--primary); outline-offset: -6px; }
table.grid tbody tr, #mbody table.list tr[data-key] { cursor: pointer; }
#mbody table.list tr[data-key]:hover { background: var(--hover); }
table.grid td.inh { color: var(--muted); font-style: italic; }
table.grid th.op { padding: 4px 3px; overflow: visible; } /* in line with the cells below */
table.grid th.op svg { vertical-align: -2px; margin-left: 2px; }
table.grid th .headtick { display: inline-block; width: 16px; height: 16px; border: 1.5px solid var(--muted); border-radius: 4px;
        vertical-align: middle; cursor: pointer; margin-right: 4px; text-align: center; line-height: 13px; font-size: 12px; color: transparent;
  color: var(--text); cursor: pointer; } /* as a box of an entry: no colour, the tick as the text (white in dark mode) */
table.grid td.op { padding: 2px 3px; text-align: left; white-space: nowrap; }
table.grid td.op .tick { margin-right: 3px; }
table.grid td.op button.copykey, table.grid td.op button.rowpdf { border: 0 !important; padding: 0 2px !important; margin: 0 2px 0 0; vertical-align: middle; }
table.grid td.op .copyslot { display: inline-block; width: 17px; margin-right: 2px; }
table.grid td.op button.rowpdf svg, table.grid td.op button.copykey svg { vertical-align: -2px; }
button.rowpdf.faded { opacity: .35; } button.rowpdf.faded:hover { opacity: .8; }
a.fieldicon { display: inline-block; padding: 0 2px; vertical-align: middle; text-decoration: none; font-size: 12px; }
a.fieldicon img { vertical-align: -2px; border-radius: 2px; }
table.grid td.op button { background: transparent; border: 1px solid var(--border); border-radius: 6px; color: var(--primary);
                          cursor: pointer; padding: 0 6px; font-size: 13px; line-height: 18px; }
.loading { padding: 12px; }

/* Log */
ul.notes { margin: 0; padding-left: 20px; } ul.notes li { margin: 4px 0; }
.qwarn { padding: 8px 12px; border-radius: 10px; background: var(--hover); border-left: 4px solid var(--warn); margin-bottom: 12px; }
.qrow { display: flex; gap: 8px; align-items: center; padding: 8px 10px; border: 1px solid var(--border); border-radius: 10px; margin-bottom: 8px; background: var(--card); }
.qrow button { padding: 6px 12px; font-size: 13px; min-width: 8.5em; }
.qedit { display: flex; gap: 8px; margin-top: 10px; }
.qedit input { flex: 1; font: 14px ui-monospace, Menlo, monospace; padding: 6px 8px; border: 1px solid var(--border); border-radius: 6px; background: var(--card); color: var(--text); }
.qframe { padding: 10px 12px; border: 1px solid var(--border); border-radius: 10px; margin-bottom: 8px; background: var(--card); }
.qactions button { padding: 8px 16px; font-size: 14px; min-width: 7em; white-space: nowrap; flex: none; } /* Confirm, Stop and the others the same size, never squeezed */
.qvals { margin: 6px 0 2px; border-collapse: collapse; } .qvals td { padding: 2px 10px 2px 0; vertical-align: top; } .qvals td.f { white-space: nowrap; }
.qtext { font-weight: 600; margin: 12px 0 8px; }
.qopts label { display: flex; gap: 10px; align-items: flex-start; padding: 8px 10px; border: 1px solid var(--border); border-radius: 10px; margin-bottom: 8px; cursor: pointer; background: var(--card); }
.qopts label:has(input:checked) { border-color: var(--chosen); box-shadow: 0 0 0 1px var(--chosen); }
.qopts input[type=radio] { margin-top: 3px; }
.qopts .qlabel { font-weight: 500; }
.qbib { font-family: ui-monospace, Menlo, monospace; font-size: 12.5px; margin-top: 4px; }
.dblpinline .card { margin: 0 0 8px 2ch; padding: 8px 10px; }
.qbib table { border-collapse: collapse; } .qbib td { padding: 0 6px 0 0; vertical-align: top; } .qbib td.f { color: var(--muted); white-space: nowrap; }
.qsub { color: var(--muted); margin-top: 6px; font-size: 13px; }
.qactions { display: flex; flex-wrap: wrap; gap: 10px 12px; margin-top: 14px; align-items: center; } /* too many buttons for one line: the rest go on the next */
.qactions input { flex: 1; font: 14px ui-monospace, Menlo, monospace; padding: 6px 8px; border: 1px solid var(--border); border-radius: 6px; background: var(--card); color: var(--text); }
.actionscard { flex: 1; min-height: 0; display: flex; flex-direction: column; margin: 0; }
.tabs button .waiting { display: inline-block; width: 9px; height: 9px; border-radius: 50%; background: var(--busy); margin-left: 7px;
                        box-shadow: 0 0 0 2px rgba(255,255,255,.6); animation: ledpulse 1s ease-in-out infinite alternate; }
.tabs button .waiting.idle { background: var(--ok); animation: none; } /* green: no question waiting */
.tabs button .waiting.review { background: var(--warn); animation: none; } /* amber, steady: proposals or suspected errors to decide on; red blinking is a question only (Erik, 2026-12-11) */
.logcard { flex: 1; min-height: 0; display: flex; flex-direction: column; margin: 0; }
/* The Activity tab: what runs and its progress fixed at the top, the report scrolls below. */
.acthead { flex: none; margin: 0 0 12px; }
.actbody { flex: 1; min-height: 0; display: flex; gap: 12px; }
.actbody .logcard { flex: 3; min-width: 0; }
.actside { flex: 1; min-width: 260px; max-width: 440px; overflow: auto; }
.actside .card { margin: 0 0 12px; }
.progress { position: relative; height: 18px; border-radius: 9px; background: var(--border); margin: 12px 0 4px; overflow: hidden; }
.progress > div { height: 100%; width: 0; background: var(--primary); transition: width .4s; }
.progress > span { position: absolute; inset: 0; text-align: center; font-size: 12px; line-height: 18px; color: var(--text); }
.actstep { margin-top: 8px; }
#actjobs td { font-size: 13px; vertical-align: top; }
#actjobs tr[data-job] { cursor: pointer; }
#actjobs tr.sel td { background: var(--hover); }
#actjobs .src { font-weight: 600; }
.prop { border-top: 1px solid var(--border); padding: 10px 0; }
.prop:first-child { border-top: none; }
.prop table td { font-size: 13px; vertical-align: top; }
.prop td.pold { color: var(--muted, #777); white-space: pre-wrap; max-width: 260px; }
.prop table { width: 100%; }
.prop td.pold.long { max-width: none; width: 35%; }
.prop td.pnew.long { width: 55%; }
.prop td textarea { resize: vertical; line-height: 1.45; }
.prop td input[type=text], .prop td textarea { width: 100%; box-sizing: border-box; font: inherit; padding: 4px 6px;
       border: 1px solid var(--border); border-radius: 6px; background: var(--card); color: var(--text); }
.prop .pprob { color: var(--danger); font-size: 12px; }
.prop .pbar { display: flex; gap: 8px; align-items: center; margin-top: 8px; }
.sus { border-top: 1px solid var(--border); padding: 8px 0; font-size: 13px; }
.sus:first-child { border-top: none; }
.sus .sev { white-space: pre-wrap; margin: 4px 0; }
.report { flex: 1; min-height: 0; overflow: auto; font: 13px/1.45 ui-monospace, Menlo, monospace; white-space: pre-wrap; }
.report .rstep { font-weight: 600; margin-top: 6px; }
.report .rwarn { color: var(--warn); }
.report .rissue { font-weight: 600; }
.report .ract { color: var(--muted); }
.report .rblank { height: .6em; }
/* The warnings and the result, at the end of the report: one flow (Erik, 2026-11-29). */
.report .rsection { margin-top: 16px; padding-top: 10px; border-top: 1px solid var(--border); font: 14px/1.45 system-ui, sans-serif; white-space: normal; }
.report .rsection h3 { margin: 0 0 8px; font-size: 15px; font-weight: 500; }
pre.log { flex: 1; min-height: 0; overflow: auto; margin: 0; white-space: pre-wrap; font: 12px/1.4 ui-monospace, Menlo, monospace; }

/* Pop-ups */
table.choose .chc { width: 1.6em; padding: 2px; text-align: center; font-size: 15px; }
#overlay { position: fixed; inset: 0; background: rgba(0,0,0,.35); display: none; z-index: 10;
           align-items: flex-start; justify-content: center; padding: 24px 16px; } /* top: under the header (placeOverlay) */
#overlay.open { display: flex; }
.modal { background: var(--bg); border: 2px solid var(--popup); border-radius: 12px; box-shadow: 0 8px 32px rgba(0,0,0,.35);
         width: min(980px, 100%); max-height: 100%; /* the overlay: under the header, less its padding */ display: flex; flex-direction: column; }
.modal-bar { display: flex; align-items: center; gap: 8px; padding: 8px 12px; border-bottom: 1px solid var(--border); flex: none; }
.modal-bar .mtitle { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.modal-bar button { background: transparent; border: 0; color: var(--text); font-size: 18px; cursor: pointer; padding: 2px 8px; border-radius: 6px; }
.modal-bar button:hover { background: var(--hover); }
.modal-body { overflow: auto; padding: 16px; }
.columns { column-width: 160px; column-gap: 16px; }
.columns label { display: block; margin: 2px 0; font-size: 14px; break-inside: avoid; white-space: nowrap; }
#tray { position: fixed; left: 16px; bottom: 16px; z-index: 15; display: none; gap: 10px; align-items: center; flex-wrap: wrap;
        background: var(--card); border: 1px solid var(--border); border-radius: 12px; box-shadow: var(--shadow); padding: 8px 12px; font-size: 13px; }
#tray.show { display: flex; }
#tray .part { display: flex; gap: 6px; align-items: center; }
table.compare { border-collapse: collapse; width: 100%; font-size: 13px; }
table.compare td, table.compare th { padding: 5px 8px; border-bottom: 1px solid var(--border); vertical-align: top; text-align: left; }
table.compare td.f { color: var(--muted); font-family: ui-monospace, Menlo, monospace; white-space: nowrap; width: 120px; }
table.compare tr.diff td:not(.f) { background: rgba(255,166,0,.12); }
table.compare td.kept { box-shadow: inset 2px 0 0 var(--ok); }
#toast { position: fixed; left: 50%; bottom: 24px; transform: translate(-50%, 40px); opacity: 0; transition: all .2s;
         background: #323232; color: #fff; padding: 10px 16px; border-radius: 10px; box-shadow: 0 4px 16px rgba(0,0,0,.3);
         display: flex; gap: 12px; align-items: center; z-index: 20; font-size: 14px; pointer-events: none; }
#newversion { padding: 8px 16px; text-align: center; background: var(--danger); color: #fff; }
#toast.show { transform: translate(-50%, 0); opacity: 1; pointer-events: auto; }
pre.dblpbib { white-space: pre-wrap; font-size: 13px; margin: 8px 0 0; }
#dblpresults .tick { cursor: pointer; }
#dblpresults .tick.on, #dblpresults .tick.kept { cursor: default; }
#banner { display: none; background: var(--warn); color: #000; padding: 8px 16px; flex: none; }
</style>
</head>
<body>
<header>
  <svg class="logo" viewBox="0 0 32 32" aria-hidden="true"><rect width="32" height="32" rx="7" fill="#03a9f4"/><path d="M5 9.5c3.5-1.8 7.5-1.6 10.4 1.2v14c-2.9-2.6-6.9-2.8-10.4-1.2z" fill="#fff"/><path d="M27 9.5c-3.5-1.8-7.5-1.6-10.4 1.2v14c2.9-2.6 6.9-2.8 10.4-1.2z" fill="#fff"/><path d="M8 13.5h4.5M8 16.5h4.5M8 19.5h4.5M19.5 13.5H24M19.5 16.5H24M19.5 19.5H24" stroke="#03a9f4" stroke-width="1.2" stroke-linecap="round"/></svg>
  <span class="ver" title="bibdb_manager version">{{.Version}}</span>
  <span class="title">{{.Library}}</span>
  <nav class="tabs" id="tabs">
    <button data-tab="status">Status</button>
    <button data-tab="search">Search</button>
    <button data-tab="tables">Tables</button>
    <button data-tab="dblp">Search DBLP</button>
    <button data-tab="groups">Collections</button>
    <button data-tab="plugins">Plugins</button>
    <button data-tab="dialogue">Dialogue<span class="waiting idle" title="No question waiting"></span></button>
    <button data-tab="tasks">Tasks</button>
    <button data-tab="activity">Activity<span class="led" id="led" title=""></span></button>
    <button data-tab="stats">Statistics</button>
  </nav>
  <span class="conn" id="conn"></span>
  <img class="lukani off" id="lukani" src="{{.LukaniLogo}}" alt="Lukani" title="Not connected to Lukani">
</header>
<div id="banner"></div>
<main>
  <section class="panel" id="panel-status" hidden><div class="narrow" id="status"><p class="muted">Loading…</p></div></section>
  <section class="panel fill" id="panel-search" hidden></section>
  <section class="panel" id="panel-tables" hidden><div class="narrow">
    <p class="muted" style="font-size:13px;margin:0 0 12px">Each table can have a tab of its own: choose the ones to show in the tab bar.</p>
    <div id="tablelist"><p class="muted">Loading…</p></div></div></section>
  <section class="panel" id="panel-dblp" hidden><div class="narrow" style="max-width:1100px">
    <div class="card"><form id="dblpform" style="display:flex;gap:6px;align-items:center"><input type="search" id="dblpq" placeholder="Words of the title, venue, year or authors; a DBLP key; or an ORCID" style="flex:1"><button class="action" type="submit">Search</button></form>
      <p class="muted" style="font-size:13px;margin:8px 0 0">Searches the local DBLP store. A tick: in the library; tick an open box to add the record (preferred key, checks).</p></div>
    <div id="dblpresults"></div></div></section>
  <section class="panel" id="panel-groups" hidden><div class="narrow">
    <p class="muted" style="font-size:13px;margin:0 0 12px">A collection chosen here gets a tab of its own: the entries with a member tick (shift-click ticks a range). Groups are the library's own (BibTeX groups); a new group is made by giving it a first member. The others are a plugin's: Zotero's collections, reposiTUm's status.</p>
    <div class="card"><div style="display:flex;gap:6px;align-items:center"><input type="text" id="newgroup" placeholder="New group name" style="flex:1"><button class="action" id="newgroupgo">Open</button></div></div>
    <div class="card"><h2>Groups <span class="muted" style="font-weight:normal;font-size:13px">BibTeX groups</span></h2><div id="grouplist" style="display:flex;flex-wrap:wrap;gap:6px"><p class="muted">Loading…</p></div></div><div id="plugingroups"></div></div></section>
  <section class="panel" id="panel-tasks" hidden><div class="narrow">
    <div class="card"><h2>Checks</h2><div class="actbtns">
        <button class="plain" data-action="check" title="Check the library">Check</button>
        <button class="plain" data-action="fix_duplicates" title="Resolve title duplicates">Fix duplicates</button>
        <button class="plain" data-action="fix_crossref_types" title="Give crossref parents the type their children need (a paper in proceedings, a chapter in a book)">Crossref types</button>
        <button class="plain" data-action="align_countries" title="Country names in booktitles, as the Country names in titles table has them">Country names in titles</button></div>
    </div>
    <div class="card"><h2>Contributors</h2><div class="actbtns">
        <button class="plain" data-action="enrich" title="Absorb DBLP names and ORCIDs, enrich from ORCID profiles, merge ORCID duplicates">Enrich contributors</button>
        <button class="plain" data-action="enrich_matched" title="As Enrich contributors, but without asking about names that differ from the ORCID profile">Enrich, matched ORCIDs only</button>
        <button class="plain" data-action="refresh_orcid" title="Fetch the ORCID profiles again, the oldest first (Stop when it is enough)">Refresh ORCID</button>
        <button class="plain" data-action="merge_orcid" title="Merge contributors that share an ORCID, or whose ORCIDs were merged by ORCID">Merge ORCID duplicates</button>
        <button class="plain" data-action="disambiguate" title="Resolve names that several contributors share, entry by entry">Disambiguate contributors</button>
        <button class="plain" data-action="triage" title="Triage the author/editor values that lost a challenge">Triage contributor mappings</button>
        <button class="plain" data-action="triage_aliases" title="Name forms used in one entry only: generalise them, or keep them there">Triage contributor aliases</button></div>
    </div>
    <div class="card"><h2>PDF</h2><div class="actbtns">
        <button class="plain" data-action="get_pdfs" title="Download missing PDFs from the url fields ending in .pdf">Get from URL</button>
        <button class="plain" data-action="get_arxiv" title="Download missing PDFs of arXiv eprints from arXiv (one every 3 s; Stop when it is enough)">Get from arXiv</button>
        <button class="plain" data-action="split_volumes" data-llm title="Cut the papers' PDFs from their book's or proceedings' PDF: the page finder places what it can, and those are cut at once; the LLM of your choice, if any, places the rest, volume by volume, each its proposal in the Dialogue tab (applying it cuts them)">Split books/proceedings</button>
        <button class="plain" data-action="check_pdfs" title="Check the PDFs (health, own title, duplicates), going on where the last check stopped (Stop when it is enough)">Check</button>
        <button class="plain" data-action="check_pdfs_new" title="Check the PDFs from the first one again">Check from the start</button>
        <button class="plain" data-action="add_failed" title="Add the URLs of the last failed downloads to Bad URLs, so that Get skips them">Add failed</button></div>
    </div>
    <div class="card"><h2>DOI</h2><div class="actbtns">
        <button class="plain" data-action="check_dois" title="Check at doi.org that the DOIs are registered, going on where the last check stopped (Stop when it is enough); the number: DOIs found not registered">Check</button>
        <button class="plain" data-action="check_dois_new" title="Check the DOIs from the first one again">Check from the start</button>
        <button class="plain" data-action="check_dois_unchecked" hidden title="Check the DOIs stored without doi.org's answer (offline, or doi.org did not answer)">Unchecked</button></div>
    </div>
    <div class="card"><h2>URL</h2><div class="actbtns">
        <button class="plain" data-action="check_urls" title="Visit the URLs, going on where the last check stopped (Stop when it is enough): a dead one (404, 410, no such host) that is not needed to find the publication can be dropped; the number: dead URLs not kept">Check</button>
        <button class="plain" data-action="check_urls_new" title="Check the URLs from the first one again">Check from the start</button>
        <button class="plain" data-action="check_short_urls" title="Check that each short link (shorturl) leads to its url: one leading elsewhere is dropped (a new one is made when a bib file needs it); a url that is a short link gets the full URL it leads to">Check short links</button></div>
    </div>
    <div class="card"><h2>DBLP</h2><div class="actbtns">
        <button class="plain" data-action="update_dblp" title="Import the DBLP export into the local DBLP cache (downloaded from dblp_url, or from Downloads)">Update cache</button>
        <button class="plain" data-action="update_entries" title="Update every entry with a DBLP key from the DBLP cache">Update entries</button>
        <button class="plain" data-action="fix_candidates" title="Link entries without a DBLP key to DBLP records">Candidates</button>
        <button class="plain" data-action="watch" title="Check the watched persons and ORCIDs for missing publications">Watch</button>
        <button class="plain" data-action="derive_short_forms" title="Derive the short forms DBLP uses for journals, series and publishers that we map to an explicit form (for &quot;shorten&quot; in follow mode; a curated short form goes first)">Short forms</button>
        <button class="plain" id="dblplookup" title="Find an entry in the local DBLP cache, and add it to the library">Lookup</button></div>
    </div>
{{range .Plugins}}{{if .TabTasks}}    <div class="card"><h2>{{.Name}} <span class="muted" style="font-size:12px">(plugin)</span></h2><div class="actbtns">
{{$p := .Name}}{{range .TabTasks}}        <button class="plain" data-plugin="{{$p}}" data-task="{{.Label}}"{{if .Choose}} data-choose="1"{{end}} title="{{.Title}}">{{.Label}}</button>
{{end}}    </div></div>
{{end}}{{end}}    <div class="card"><h2>Other</h2><div class="actbtns">
        <button class="plain" data-action="entry_actions" title="Run the group assignment rules (entry_actions)">Entry actions</button>
        <button class="plain" data-action="audit" title="Report mapping rows that never apply">Audit mappings</button>
        <button class="plain" data-action="push" title="Push the changes of this machine to the shared DB folder now">Push</button></div>
    </div>
    <p class="muted" style="font-size:13px">A task runs in the Activity tab; its questions come in the Dialogue tab.</p>
  </div></section>
  <section class="panel" id="panel-dialogue" hidden><div class="narrow">
    <div class="card">
      <div class="state"><span class="dot ok" id="dlgdot"></span><div><b id="dlgtitle">No question</b><br><span class="muted" id="dlgstate">The questions of a task come here. Start one in the Tasks tab.</span></div>
        <span style="margin-left:auto"></span>
        <button class="action" id="dlgopen" hidden>Answer the question</button>
        <button class="action danger" id="dlgstop" hidden title="Stop the job, as Ctrl-C does">Stop</button></div>
    </div>
    <div class="card" id="propcard" hidden><h2>Proposals <span class="muted" style="font-size:12px">(from agents and plugins; nothing changes until you apply)</span></h2><div id="props"></div></div>
    <div class="card" id="suscard" hidden><h2>Suspected errors, reported by agents <span class="muted" style="font-size:12px">(with their evidence: decide on each)</span></h2><div id="sus"></div></div>
    <div class="card" id="dlghistcard" hidden><h2>Answers</h2><table class="list" id="dlghist"></table></div>
    <div class="card" id="appcard" hidden><h2>Problems with the app, reported by agents <span class="muted" style="font-size:12px">(for a development session, with your go-ahead)</span></h2><div id="appprobs"></div></div>
    <div class="card" id="proprecentcard" hidden><h2>Recent proposals</h2><table class="list" id="proprecent"></table></div>
  </div></section>
  <section class="panel" id="panel-plugins" hidden><div class="narrow"><div id="pluginlists"><p class="muted">Loading…</p></div></div></section>
  <section class="panel" id="panel-stats" hidden><div class="narrow"><div class="card"><h2>Library statistics <button class="plain" id="statsrefresh">Refresh</button></h2><div id="stats"><p class="muted">Loading…</p></div></div>
    <div class="card"><h2>Homework</h2><div id="homework"><p class="muted">Loading…</p></div></div></div></section>
  <section class="panel fill" id="panel-activity" hidden>
    <div class="card acthead">
      <div class="state"><span class="dot ok" id="actdot"></span><div><b id="acttitle">Nothing runs</b><br><span class="muted" id="actstate"></span></div>
        <span style="margin-left:auto"></span>
        <button class="action" id="actanswer" hidden title="The task waits for an answer, in the Dialogue tab">Answer the question</button>
        <button class="action danger" id="actstop" hidden title="Stop the task, as Ctrl-C does">Stop</button></div>
      <div class="progress" id="actbar" hidden><div id="actbarfill"></div><span id="actbartext"></span></div>
      <table class="list actstep" id="actstep" hidden><tr><td class="field">step</td><td id="dlgstep"></td></tr><tr><td class="field">item</td><td id="dlgsub"></td></tr>
        <tr><td class="field">now</td><td id="dlgnow"></td></tr></table>
    </div>
    <div class="actbody">
      <div class="card logcard"><h2>Report
        <button class="plain" id="logend">To the end</button> <button class="plain" id="actback" hidden title="Show the task that runs now, or the last one">Back to the current task</button></h2>
        <div class="report" id="reportbox"><div class="log" id="log"></div>
          <div class="rsection" id="dlgnotescard" hidden><h3>Warnings</h3><div id="dlgnotes"></div></div>
          <div class="rsection" id="dlgoutcard" hidden><h3 id="dlgouttitle">Result</h3><div id="dlgout"></div></div></div></div>
      <div class="actside">
        <div class="card"><h2>Activities <span class="muted" style="font-size:12px">(all, with their source; click one for its report)</span></h2><table class="list" id="actjobs"></table></div>
      </div>
    </div>
  </section>
</main>
<template id="tabletpl">
  <div class="tablehelp thelp"></div>
  <div class="searchbar"><input type="search" class="tq" placeholder="Filter: words in any column" autocomplete="off">
    <button class="action tadd" title="Add a row">+</button></div>
  <div class="searchinfo"><span class="tcount muted"></span></div>
  <div class="gridbox tbox"><table class="list ttable"><thead><tr></tr></thead><tbody></tbody></table><div class="loading muted tmore"></div></div>
</template>
<template id="searchtpl">
  <div class="selbar" hidden><b class="selname"></b><span class="selinfo muted"></span>
    <button class="action selsave">Save</button><button class="action selsync">Sync</button><button class="action selgit" hidden title="Commit the .bib and .keys files (only these two) and push them">Git Push</button><button class="action selmatch" hidden>Match DBLP candidates</button><button class="action seldup" hidden>Fix duplicates</button><button class="plain selclose">Close</button>
    <span class="selmsg"></span></div>
  <div class="searchtop"><div class="searchleft">
  <div class="searchbar"><input type="search" class="q" placeholder="Filter: words from the key, alias, title, authors, editors, year, venue, DOI (empty: all entries)" autocomplete="off"></div>
  <div class="searchinfo"><span class="count muted"></span><button class="toggle selonly" hidden title="Show only the selected entries (green and amber)">Selection</button>
    <select class="groupadd" title="Limit the list to the entries in a group"></select><span class="groupchips" style="display:inline-flex;gap:6px"></span>
    <button class="plain choosecols">Columns…</button><button class="plain resetcols">Default layout</button>
    <span class="muted hint">Click a header to sort, drag it to move, drag its edge to resize. Grey: taken from the crossref parent.</span></div>
  </div><div class="ticks">
    <label class="muted" title="Also find the words in the entries' abstracts"><input type="checkbox" class="inabs"> Include abstracts</label>
    <label class="muted" title="Show a column to tick the entries to merge; those ticked gather in the tray at the bottom"><input type="checkbox" class="defmerge"> Define merge</label>
    <label class="muted" title="Show a column to tick the entries for an e-mail; those ticked gather in the tray at the bottom"><input type="checkbox" class="defmail"> Prepare e-mail</label>
    <label class="muted" title="Show a column to tick the entries to put in a group, or to move from one group to another; those ticked gather in the tray at the bottom"><input type="checkbox" class="defgroup"> Move/add to group</label>
  </div></div>
  <div class="gridbox"><table class="grid"><colgroup></colgroup><thead><tr></tr></thead><tbody></tbody></table><div class="loading muted gridmore"></div></div>
</template>
<div id="overlay"><div class="modal">
  <div class="modal-bar"><button id="mback" title="Back">‹</button><span class="mtitle" id="mtitle"></span><button id="mclose" title="Close (Esc)">×</button></div>
  <div class="modal-body" id="mbody"></div>
</div></div>
<script>
"use strict";
const BASE = "{{.Base}}";
const STARTED = "{{.Started}}";
const $ = (id) => document.getElementById(id);

// ---- preferences: kept by the service in web_ui.json in the local DB folder ----
let prefs = {}, prefsTimer;
async function loadPrefs() { try { prefs = await get("/api/prefs", "json") || {}; } catch (e) { prefs = {}; } }
function load(name, dflt) { return prefs[name] !== undefined ? prefs[name] : dflt; }
function save(name, v) { // written shortly after the last change
  prefs[name] = JSON.parse(JSON.stringify(v));
  clearTimeout(prefsTimer);
  prefsTimer = setTimeout(() => { fetch(BASE + "/api/prefs", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(prefs) }).catch(lost); }, 500);
}

// ---- connection ----
let stopped = false;
async function get(path, kind) {
  const r = await fetch(BASE + path, { cache: "no-store" });
  if (!r.ok) throw new Error(r.status + " " + (await r.text()));
  $("conn").textContent = "";
  return kind === "json" ? r.json() : r.text();
}
function lost(e) {
  if (e instanceof TypeError) {
    $("conn").textContent = stopped ? "service stopped" : "no connection to the service";
    waitForService();
  }
}
// waitForService reloads the page once the service answers again after a restart (a new
// start time; the address stays the same: web_restore.go), with its tabs.
let waitingForService = false;
function waitForService() {
  if (waitingForService) return;
  waitingForService = true;
  const tick = setInterval(async () => {
    try {
      const r = await fetch(BASE + "/api/started", { cache: "no-store" });
      if (!r.ok) return;
      if ((await r.text()).trim() !== STARTED) { clearInterval(tick); location.reload(); return; }
      clearInterval(tick); waitingForService = false; $("conn").textContent = ""; // the same service: a hiccup
    } catch (err) { /* not back yet */ }
  }, 2000);
}
// The Edit and Contributor tabs, kept across a restart (web_restore.go).
function keepEditTabs() { save("edittabs", Object.keys(views).filter((n) => /^(edit|author)-/.test(n))); }

// ---- tabs: all panels stay in the page, so each keeps its state ----
const onShow = {}, timers = {};
// The tabs before v30.205 (Erik, 2026-11-28): Actions became Dialogue (its questions) and
// Tasks (what can be run); Log became Activity.
const oldTabNames = { actions: "dialogue", log: "activity" };
let current = "";
function showTab(name) {
  name = oldTabNames[name] || name; // links and saved tabs from before v30.205
  if (!$("panel-" + name)) name = "search";
  if (current === "dialogue" && name !== "dialogue" && qOpen) { qOpen = false; qShown = ""; closePopup(); } // back when the tab is shown again
  else if (name !== current && $("overlay").classList.contains("open")) { // a pop-up belongs to the tab it was opened on: kept for it (Erik, 2026-12-23)
    tabPopups[current] = { stack: stack.slice(), scroll: $("mbody").scrollTop };
    stack = []; $("overlay").classList.remove("open");
  }
  const was = current;
  current = name;
  for (const b of document.querySelectorAll(".tabs button")) b.classList.toggle("active", b.dataset.tab === name);
  for (const p of document.querySelectorAll(".panel")) p.hidden = p.id !== "panel-" + name;
  history.replaceState(null, "", "#" + name);
  if (onShow[name]) onShow[name]();
  const kept = name !== was && tabPopups[name];
  if (kept && kept.stack.length) { // the pop-up this tab had open, shown afresh where it was
    delete tabPopups[name];
    stack = kept.stack;
    show(stack[stack.length - 1]).then(() => { $("mbody").scrollTop = kept.scroll; });
  }
}
// tabPopups are the pop-ups of the tabs not shown: each tab's own comes back with it.
var tabPopups = {}; // var: showTab may run before this line
$("tabs").addEventListener("click", (e) => {
  const b = e.target.closest("button[data-tab]");
  if (!b) return;
  if (e.target.closest(".tabx")) { e.stopPropagation(); views[b.dataset.tab] && views[b.dataset.tab].closeSelect(); return; }
  showTab(b.dataset.tab);
});
// ---- the order of the tabs: the fixed ones can be dragged (the order is kept in the
// preferences); the Select, edit and author tabs always follow Search, in their order.
const linkedTab = (name) => /^(sel|edit|author|merge|mail|tbl|grp)-/.test(name);
function arrangeTabs() {
  const bar = $("tabs");
  const all = [...bar.querySelectorAll("button[data-tab]")];
  const fixed = all.filter((b) => !linkedTab(b.dataset.tab));
  const linked = all.filter((b) => linkedTab(b.dataset.tab) && !/^(tbl|grp)-/.test(b.dataset.tab));
  const grouptabs = all.filter((b) => /^grp-/.test(b.dataset.tab)); // follow the Groups tab
  const tables = all.filter((b) => /^tbl-/.test(b.dataset.tab)); // follow the Tables tab, in the order chosen there
  const rank = (b) => /^sel-/.test(b.dataset.tab) ? 0 : 1; // the Select tabs first, then the edit tabs
  linked.sort((a, b) => rank(a) - rank(b));
  const order = load("taborder", []).map((n) => oldTabNames[n] || n);
  if (order.includes("dialogue")) for (const n of ["activity", "tasks"]) if (!order.includes(n)) order.splice(order.indexOf("dialogue") + 1, 0, n); // new tabs after Dialogue
  fixed.sort((a, b) => {
    const ia = order.indexOf(a.dataset.tab), ib = order.indexOf(b.dataset.tab);
    return (ia < 0 ? 999 + fixed.indexOf(a) : ia) - (ib < 0 ? 999 + fixed.indexOf(b) : ib);
  });
  for (const b of fixed) {
    bar.appendChild(b);
    if (b.dataset.tab === "search") for (const l of linked) bar.appendChild(l);
    if (b.dataset.tab === "tables") for (const t of tables) bar.appendChild(t);
    if (b.dataset.tab === "groups") for (const t of grouptabs) bar.appendChild(t);
  }
}
let draggedTab = "";
$("tabs").addEventListener("dragstart", (e) => {
  const b = e.target.closest("button[data-tab]");
  if (!b || linkedTab(b.dataset.tab)) { e.preventDefault(); return; }
  draggedTab = b.dataset.tab; e.dataTransfer.effectAllowed = "move"; e.dataTransfer.setData("text/plain", draggedTab);
});
$("tabs").addEventListener("dragover", (e) => {
  const b = e.target.closest("button[data-tab]");
  if (!draggedTab || !b || linkedTab(b.dataset.tab)) return;
  e.preventDefault();
  for (const x of $("tabs").querySelectorAll(".tabdrop")) x.classList.remove("tabdrop");
  b.classList.add("tabdrop");
});
$("tabs").addEventListener("dragleave", (e) => { const b = e.target.closest("button[data-tab]"); if (b) b.classList.remove("tabdrop"); });
$("tabs").addEventListener("drop", (e) => {
  const b = e.target.closest("button[data-tab]");
  for (const x of $("tabs").querySelectorAll(".tabdrop")) x.classList.remove("tabdrop");
  if (!draggedTab || !b || linkedTab(b.dataset.tab) || b.dataset.tab === draggedTab) { draggedTab = ""; return; }
  e.preventDefault();
  const names = [...$("tabs").querySelectorAll("button[data-tab]")].map((x) => x.dataset.tab).filter((n) => !linkedTab(n));
  names.splice(names.indexOf(draggedTab), 1);
  const r = b.getBoundingClientRect(), after = e.clientX > r.left + r.width / 2;
  names.splice(names.indexOf(b.dataset.tab) + (after ? 1 : 0), 0, draggedTab);
  save("taborder", names);
  draggedTab = "";
  arrangeTabs();
});
$("tabs").addEventListener("dragend", () => { draggedTab = ""; for (const x of $("tabs").querySelectorAll(".tabdrop")) x.classList.remove("tabdrop"); });

function every(name, ms, fn) { // fn runs every ms while the tab is shown
  clearInterval(timers[name]);
  timers[name] = setInterval(() => { if (current === name && !stopped) fn(); }, ms);
}

// ---- PDFs dropped on an entry (a row, an entry's pop-up, an author's list) ----
function draggingFiles(e) { return e.dataTransfer && [...e.dataTransfer.types].includes("Files"); }
// A note at the bottom with an Undo button, for 10 seconds.
let toastTimer;
function toast(text, undo) {
  let t = $("toast");
  if (!t) { t = document.createElement("div"); t.id = "toast"; document.body.appendChild(t); }
  t.innerHTML = esc(text) + (undo ? ' <button class="action">Undo</button>' : "");
  t.className = "show";
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.className = ""; }, 10000);
  if (undo) t.querySelector("button").onclick = async () => {
    t.className = "";
    try {
      const r = await fetch(BASE + "/api/pdfundo/" + undo, { method: "POST" });
      if (!r.ok) { alert(await r.text()); return; }
      const d = await r.json();
      pdfChanged(d.key);
      toast("Undone: the PDF of " + d.key + " is as it was.");
    } catch (e) { lost(e); }
  };
}
// pdfChanged shows an entry's PDF state anew: its rows and an open pop-up.
async function pdfChanged(key) {
  let has = false;
  try { has = (await get("/frag/entry/" + encodeURIComponent(key))).includes('data-pdf="'); } catch (e) {}
  for (const v of Object.values(views)) if (v instanceof SearchView) {
    const row = v.rows.find((r) => r.k === key);
    if (row && row.pdf !== has) { row.pdf = has; const top = v.el.gridbox.scrollTop; v.renderRows(0); v.el.gridbox.scrollTop = top; }
  }
  const top = stack[stack.length - 1];
  if ($("overlay").classList.contains("open") && top) show(top);
}
// downloadPDF downloads an entry's PDF from its url or eprint, as a job (step 25), staying
// where the user is; the icon or pop-up follows when it is done.
async function downloadPDF(key) {
  await entryPDFJob("get_pdf", key, "Downloading the PDF of " + key + " …", "Downloaded the PDF of " + key + ".", "No PDF for " + key + ": see the Activity tab.");
}
// entryPDFJob runs an entry's PDF job (download, title check) and follows it: a question it
// asks (logged in? is it the entry's PDF?) opens in the Actions tab, after which the page
// goes back to where the user was; the entry's icon and pop-up follow.
async function entryPDFJob(action, key, startText, okText, failText) {
  try {
    const r = await fetch(BASE + "/api/actions/start", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action, given: [key] }) });
    if (!r.ok) { if (startText) alert(await r.text()); return; } // a check after a drop: silent when the service is busy
  } catch (e) { lost(e); return; }
  if (startText) toast(startText);
  let back = "";
  for (let i = 0; i < 1800; i++) { // a browser download (JSTOR) waits for the user
    await new Promise((res) => setTimeout(res, 1000));
    let d; try { d = await get("/api/actions", "json"); } catch (e) { return; }
    if (d.asking && !back) { back = current; closePopup(); showTab("dialogue"); loadActions(); }
    if (!d.running) {
      if (back && back !== "dialogue") { if (qOpen) { qOpen = false; closePopup(); } showTab(back); }
      await pdfChanged(key);
      if (okText || failText) toast(d.code ? failText : okText);
      return;
    }
  }
}
// uploadPDF stores file as the entry's PDF; asks before replacing one. True when stored.
async function uploadPDF(key, file) {
  if (!file || !(file.type === "application/pdf" || /\.pdf$/i.test(file.name))) { alert("Only a PDF file can be dropped on an entry."); return false; }
  for (let replace = false; ; replace = true) {
    try {
      const r = await fetch(BASE + "/api/pdfup/" + encodeURIComponent(key) + (replace ? "?replace=1" : ""), { method: "POST",
        headers: { "Content-Type": "application/pdf" }, body: file });
      if (r.status === 409 && !replace) {
        if (!confirm(key + " has a PDF already. Replace it with " + file.name + "? (The old one goes to the Trash.)")) return false;
        continue;
      }
      if (!r.ok) { alert("Not stored: " + await r.text()); return false; }
      const d = await r.json();
      toast(d.message, d.undo);
      entryPDFJob("check_pdf_title", key, "", "", ""); // its title, cross-checked at once (Erik, 2026-11-27)
      return true;
    } catch (e) { lost(e); alert(String(e.message || e)); return false; }
  }
}
// Dropping a file anywhere else must not open it in the browser (leaving the page).
window.addEventListener("dragover", (e) => { if (draggingFiles(e)) e.preventDefault(); });
window.addEventListener("drop", (e) => { if (draggingFiles(e)) e.preventDefault(); });

// ---- the busy light: red while data is being changed or brought up to date ----
let seenIndex = -1, wasAsking = false;
// questionAlert: a new question in the Dialogue tab is announced outside the page too
// (Erik, 2026-11-30): the browser tab's title and icon blink until it is answered, a
// short chime sounds, and, when the page is not in view, a desktop notification (a
// click brings the page up, on the Dialogue tab). Browsers allow sound and notifications
// only after a click in the page: the first click asks for the notification permission
// and readies the sound. With the setting question_notify "lukani" (Erik, 2026-12-15),
// Lukani's notifier announces it instead: the page only blinks, and chimes and notifies
// after all when the service reports that Lukani could not show it (st.notify "browser").
// Either way only after 10 seconds without an answer (Erik, 2026-12-15: answering one
// question after another in the Dialogue tab needs no notice; questionNotifyDelay):
// till then the service says st.notify "wait", and the title and icon do not blink yet.
const questionAlert = (() => {
  const title = document.title, icon = document.querySelector('link[rel="icon"]'), iconHref = icon ? icon.href : "";
  const askIcon = "data:image/svg+xml," + encodeURIComponent("<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 32 32'><rect width='32' height='32' rx='7' fill='#db4437'/><text x='16' y='24' font-size='22' font-family='sans-serif' font-weight='bold' fill='#fff' text-anchor='middle'>?</text></svg>");
  let timer = null, on = false, audio = null, note = null, told = "";
  document.addEventListener("pointerdown", () => {
    if (!audio && (window.AudioContext || window.webkitAudioContext)) audio = new (window.AudioContext || window.webkitAudioContext)();
    if (audio && audio.state === "suspended") audio.resume();
    if (window.Notification && Notification.permission === "default") Notification.requestPermission();
  }, { once: false, passive: true });
  function chime() {
    if (!audio || audio.state !== "running") return;
    const t = audio.currentTime;
    for (const [f, at] of [[880, 0], [1175, 0.18]]) {
      const o = audio.createOscillator(), g = audio.createGain();
      o.frequency.value = f; o.type = "sine";
      g.gain.setValueAtTime(0.0001, t + at); g.gain.exponentialRampToValueAtTime(0.25, t + at + 0.02);
      g.gain.exponentialRampToValueAtTime(0.0001, t + at + 0.35);
      o.connect(g).connect(audio.destination); o.start(t + at); o.stop(t + at + 0.4);
    }
  }
  function blink() {
    on = !on;
    document.title = on ? "\u2753 A question waits — " + title : title;
    if (icon) icon.href = on ? askIcon : iconHref;
  }
  return {
    start() {
      if (timer) return;
      blink(); timer = setInterval(blink, 1000);
    },
    // outside: the chime, and the browser's notification when the page is hidden; once per question.
    outside(job, question) {
      if (told === question) return;
      told = question;
      chime();
      if (window.Notification && Notification.permission === "granted" && document.hidden) {
        note = new Notification("A question waits for your answer", { body: (job ? job + " — " : "") + title, tag: "bibdb-question" });
        note.onclick = () => { window.focus(); showTab("dialogue"); note.close(); };
      }
    },
    stop() {
      if (timer) clearInterval(timer);
      timer = null; on = false;
      document.title = title;
      if (icon) icon.href = iconHref;
      if (note) { note.close(); note = null; }
    },
  };
})();
let seenProposals = 0; // open proposals at the last poll
let seenSuspects = -1; // open suspects at the last poll (-1: none seen yet)
function showLukani(on) { // its logo: in colour when the service is connected to it
  $("lukani").classList.toggle("off", !on);
  $("lukani").title = on ? "Connected to Lukani" : "Not connected to Lukani";
}
// tellNewVersion shows, until the page is reloaded, that the service runs another version than
// the page is of (Erik, 2026-12-17: an old page showed no entries, and lost a signature).
function tellNewVersion(version) {
  if (!version || version === "{{.Version}}" || $("newversion")) return;
  const b = document.createElement("div");
  b.id = "newversion";
  b.innerHTML = "Version " + esc(version) + " is running; this page is of {{.Version}}. Copy what you typed and did not save, then <button class=\"action\">Reload</button>";
  b.querySelector("button").onclick = () => location.reload();
  document.body.prepend(b);
}
let pdfInBrowser = false; // "Open the PDF" shows it in a browser tab (the service's pdf_viewer setting)
async function pollState() {
  let st;
  try { st = await get("/api/state", "json"); } catch (e) { lost(e); showLukani(false); $("led").className = "led"; $("led").style.background = "var(--muted)"; $("led").title = "no connection"; return; }
  $("led").style.background = "";
  showLukani(!!st.lukani);
  tellNewVersion(st.version);
  const tabBtn = document.querySelector('.tabs button[data-tab="dialogue"]');
  // The Dialogue tab's light (red, blinking): the current job waits for an answer,
  // wherever it was started; or the library could not load without one.
  const question = st.asking || (st.answer && !st.busy);
  const waitTitle = st.asking ? "A question waits for your answer here"
    : (st.answer && !st.busy) ? "The library is not loaded: it needed an answer. Run Check here, or bib.manager in a terminal."
    : (st.proposals || st.suspects) ? [st.proposals ? st.proposals + " proposal" + (st.proposals === 1 ? "" : "s") : "",
        st.suspects ? st.suspects + " suspected error" + (st.suspects === 1 ? "" : "s") : ""].filter(Boolean).join(" and ") + " wait for your decision here" : "";
  // A new proposal from an agent: a heads-up (Erik, 2026-12-04: one came in unnoticed).
  if (st.proposals > seenProposals) { toast("A proposal waits for your review in the Dialogue tab."); if (current === "dialogue") { propSig = ""; loadProposals(); } }
  seenProposals = st.proposals || 0;
  // A new suspected error from an agent: a heads-up too (Erik, 2026-12-11: they waited
  // unseen in the Dialogue tab, below the proposals). At the first poll, the open ones.
  if (st.suspects > Math.max(seenSuspects, 0)) {
    toast(seenSuspects < 0 ? st.suspects + " suspected error" + (st.suspects === 1 ? "" : "s") + " from agents wait for your decision in the Dialogue tab."
      : "An agent reported a suspected error: it waits for your decision in the Dialogue tab.");
    if (current === "dialogue") { susSig = ""; loadSuspects(); }
  }
  seenSuspects = st.suspects || 0;
  const dlgTitle = waitTitle || "No question waiting";
  tabBtn.innerHTML = "Dialogue" + '<span class="' + (question ? "waiting" : waitTitle ? "waiting review" : "waiting idle") + '" title="' + esc(dlgTitle) + '"></span>';
  tabBtn.title = dlgTitle;
  // A new question while the Tasks or Activity tab is shown: to the Dialogue tab.
  if (st.asking && !wasAsking && (current === "tasks" || current === "activity")) showTab("dialogue");
  // The tab's blinking title and icon too only after the delay (Erik, 2026-12-16); a
  // next question restarts the wait.
  if (st.asking) { if (st.notify === "wait") questionAlert.stop(); else questionAlert.start(); }
  if (st.asking && st.notify === "browser") questionAlert.outside(st.job, st.question);
  if (!st.asking && wasAsking) questionAlert.stop();
  wasAsking = !!st.asking;
  pdfInBrowser = !!st.pdfInBrowser;
  // The Activity tab's light: red, blinking, while work is underway (a job, the library or
  // the lists being brought up to date), green when idle and up to date.
  const what = st.busy ? "Running: " + (st.job || "a job") : st.unloaded ? "Loading the library" : st.indexing ? "Bringing the lists up to date" : "";
  // What the service does without a task is shown in the Activity tab too (v30.465; Erik,
  // 2026-12-24: the light is never red without the tab saying why).
  const bg = st.busy ? "" : what;
  if (bg !== serviceWork) { serviceWork = bg; if (current === "activity") loadActivity(); }
  $("led").className = what ? "led busy" : "led";
  $("led").title = what || ("Idle, up to date" + (st.unpushed ? " (changes not pushed yet)" : ""));
  // The number of cases on the action buttons ("Fix duplicates (1784)").
  for (const b of document.querySelectorAll("[data-action]")) {
    if (!b.dataset.label) b.dataset.label = b.textContent;
    const n = st.counts ? st.counts[b.dataset.action] : undefined;
    const pct = st.counts ? (b.dataset.action === "check_pdfs" ? st.counts.check_pdfs_done : b.dataset.action === "check_dois" ? st.counts.check_dois_done : b.dataset.action === "check_urls" ? st.counts.check_urls_done : undefined) : undefined; // where the PDF or DOI check goes on
    b.textContent = b.dataset.label + (n !== undefined ? " (" + n.toLocaleString() + ")" : "") + (pct !== undefined ? " (" + pct + "% done)" : "");
    if (b.dataset.action === "check_dois_unchecked") b.hidden = !n; // homework only when there is some
    // Lit when running it makes sense again (tasks_due.go): entries changed since its last run.
    const due = st.due ? st.due[b.dataset.action] : undefined;
    b.classList.toggle("due", !!due);
    if (b.dataset.title === undefined) b.dataset.title = b.title || "";
    b.title = due ? "Due: " + due + (b.dataset.title ? "\n" + b.dataset.title : "") : b.dataset.title;
  }
  if (seenIndex >= 0 && st.index !== seenIndex) { // a new index: refresh the tables shown
    for (const v of Object.values(views)) if (v instanceof SearchView && v.started) v.refreshRows();
  }
  seenIndex = st.index;
}
setInterval(() => { if (!stopped) pollState(); }, 2000);
// The service sees by this connection that a page is open (it then opens no other). The
// browser connects again by itself after an interruption.
if (window.EventSource) new EventSource(BASE + "/api/live");

// ---- The Dialogue tab: the job's questions as pop-ups, its warnings and answers (its result
// and output are in the Activity tab) ----
let dlg = null, qOpen = false, qShown = ""; // qShown: the question the pop-up shows (its line and position)
// ---- proposals from agents (agent_proposals.go): reviewed here, applied as one task ----
let propSig = "";
async function loadProposals() {
  let d;
  try { d = await get("/api/proposals", "json"); } catch (e) { return; }
  const sig = JSON.stringify(d.open.map((p) => [p.id, p.state, p.message])) + JSON.stringify(d.recent.map((p) => [p.id, p.state]));
  if (sig === propSig) return; // re-rendering would lose what is being decided
  propSig = sig;
  $("propcard").hidden = !d.open.length;
  const mails = new Map([...$("props").querySelectorAll(".prop[data-mail]")].map((el) => [el.dataset.mail, el])); // an e-mail keeps what is typed
  $("props").innerHTML = d.open.map(proposalHTML).join("");
  for (const el of $("props").querySelectorAll(".prop")) {
    const same = el.dataset.mail && mails.get(el.dataset.mail);
    if (same) {
      el.replaceWith(same);
      const b = same.querySelector('[data-do="draft"]'); if (b.onclick) b.disabled = d.open.find((p) => p.id === el.dataset.id).state !== "open";
    }
    else if (el.dataset.mail) wireProposedMail(el, d.open.find((p) => p.id === el.dataset.id));
    else wireProposal(el);
  }
  $("proprecentcard").hidden = !d.recent.length;
  $("proprecent").innerHTML = d.recent.map((p) => '<tr><td class="year">' + esc(new Date(p.decided || p.created).toLocaleString()) + "</td><td><b>" + esc(p.id) + "</b> " + esc(p.headline || p.reason) +
    '<br><span class="muted">' + esc(p.by || p.client) + " — " + esc(p.message || p.state) + "</span></td><td>" +
    (p.state === "applied" && p.new_entry ? '<a href="#" data-entry="' + esc(p.new_entry.key) + '">' + esc(p.new_entry.key) + "</a>" : p.state === "applied" && !p.merge && !p.table && !p.email ? '<button class="plain" data-undo="'  + esc(p.id) + '" title="Set the old values back">Undo</button>' : esc(p.state)) + "</td></tr>").join("");
  for (const a of $("proprecent").querySelectorAll("[data-entry]")) a.onclick = (e) => { e.preventDefault(); openEntry(a.dataset.entry); };
  for (const b of $("proprecent").querySelectorAll("[data-undo]")) b.onclick = () => proposalPost(b.dataset.undo, "undo", null, (m) => { b.textContent = m; });
}
// pdfSideHTML is one PDF of a comparison, the same wherever two PDFs of an entry meet (a
// merge, a plugin's PDF, a proposed one; pdf_choice.go): a link to open it (show: its path
// under BASE; none: no PDF), its name, size and pages, what its first pages say about the
// entry, and why it may not be the entry's.
const pdfAbout = (size, pages) => (size >= 1e6 ? (size / 1e6).toFixed(1) + " MB" : Math.ceil(size / 1e3) + " KB") + (pages ? ", " + pages + (pages === 1 ? " page" : " pages") : "");
function pdfSideHTML(s, show, note) {
  if (!s || !show) return '<span class="muted">(none)</span>';
  return '<a href="#" data-show="' + esc(show) + '">Open the PDF</a>' + (s.name ? ' <span class="muted">' + esc(s.name) + "</span>" : "") +
    '<br><span class="muted">' + (s.size ? pdfAbout(s.size, s.pages) : "") + (note ? (s.size ? "; " : "") + esc(note) : "") + (s.checks || []).map((c) => "<br>" + esc(c)).join("") + "</span>" +
    (s.problem ? '<div class="pprob">' + esc(s.problem) + "</div>" : "");
}
// wireShow makes the links of pdfSideHTML open their PDF: in the browser or with the viewer.
function wireShow(root, say) {
  for (const a of root.querySelectorAll("[data-show]")) a.onclick = async (e) => {
    e.preventDefault(); e.stopPropagation();
    const url = BASE + "/" + a.dataset.show;
    if (pdfInBrowser) { window.open(url, "_blank", "noopener"); return; }
    try { const r = await fetch(url, { method: "POST" }); (say || toast)(r.ok ? "Opened." : "Could not open it (" + r.status + ")."); } catch (err) { lost(err); }
  };
}
function proposedPDFRow(p, r, i) { // a PDF that an agent contributes: next to the one the entry has, as in a merge
  const present = r.old ? { size: p.pdf.old_size, pages: p.pdf.old_pages } : null;
  const offered = { name: p.pdf.name, size: p.pdf.size, pages: p.pdf.pages, checks: p.pdf.checks, problem: (r.problems || []).join("; ") };
  return '<tr><td><input type="checkbox" data-a="' + i + '"' + ((r.problems || []).length ? "" : " checked") + '></td><td><a href="#" data-entry="' + esc(r.key) + '">' + esc(r.key) + '</a><br><span class="muted">' + esc(r.title || "") + '</span></td><td class="field">pdf</td><td class="pold">' +
    pdfSideHTML(present, present ? "pdf/" + encodeURIComponent(r.key) : "", "it goes to the Trash") +
    '</td><td class="pnew"><input type="hidden" data-v="' + i + '" value="' + esc(r.new) + '">' + pdfSideHTML(offered, "proposedpdf/" + encodeURIComponent(p.id)) + "</td></tr>";
}
// An e-mail that an agent proposes (agent_propose_email.go): changed here, and saved as a draft.
function proposedMailHTML(p) {
  const m = p.email, box = (c, on, label) => '<label><input type="checkbox" class="' + c + '"' + (on ? " checked" : "") + "> " + label + "</label>";
  const lines = Math.min(30, Math.max(6, m.text.split("\n").reduce((n, l) => n + 1 + Math.floor(l.length / 110), 1)));
  return '<div class="prop" data-id="' + esc(p.id) + '" data-mail="' + esc(p.id + " " + m.keys.join(",")) + '"><div><b>' + esc(p.id) + "</b> <b>e-mail</b> from " + esc(p.by || p.client) + ", " + esc(new Date(p.created).toLocaleString()) + "<br>" + (p.headline ? "<b>" + esc(p.headline) + "</b>: " : "") + esc(p.reason) + "</div>" +
    (p.evidence ? '<details><summary>Evidence</summary><div style="white-space:pre-wrap">' + esc(p.evidence) + "</div></details>" : "") +
    (p.message ? '<div class="pprob">' + esc(p.message) + "</div>" : "") +
    '<table class="edit"><tr><td class="field">to</td><td><input type="text" class="mto" placeholder="Addresses, with commas between them (may stay empty)" value="' + esc(m.to) + '"></td></tr>' +
    '<tr><td class="field">subject</td><td><input type="text" class="msubject" value="' + esc(m.subject) + '"></td></tr>' +
    '<tr><td class="field">text</td><td><textarea class="mtext" rows="' + lines + '">' + esc(m.text) + '</textarea><pre class="muted msigtext" style="white-space:pre-wrap;font:inherit;margin:4px 0 0 8px"></pre></td></tr>' +
    '<tr><td class="field">from</td><td><select class="mfrom"></select> ' + box("msigned", m.signed, "with its signature") + "</td></tr>" +
    '<tr><td class="field">include</td><td>' + box("mbibtext", m.bib_in_text, "BibTeX in the text") + "<br>" + box("mbibfile", m.bib_file, "BibTeX as an attachment") + "<br>" + box("mpdfs", m.pdfs, "PDFs as attachments") + ' <span class="muted mpdfinfo"></span></td></tr>' +
    '<tr><td class="field">entries</td><td class="mentries"></td></tr></table>' +
    '<div class="pbar"><button class="action" data-do="draft" disabled>Save as draft</button><button class="plain" data-do="reject">Reject</button><span class="muted pmsg">' + (p.state === "applying" ? "Saving the draft…" : "") + "</span></div></div>";
}
async function wireProposedMail(el, p) {
  const q = (c) => el.querySelector("." + c), say = (m) => { q("pmsg").textContent = m; }, save = el.querySelector('[data-do="draft"]');
  el.querySelector('[data-do="reject"]').onclick = () => proposalPost(p.id, "reject", null, say);
  let d; try { d = await get("/api/mail?keys=" + encodeURIComponent(p.email.keys.join(",")), "json"); } catch (e) { lost(e); say("The mail settings could not be read: reload the page."); return; }
  const chosen = d.identities.find((x) => x.label === p.email.identity) || d.identities.find((x) => x.usual);
  q("mfrom").innerHTML = (chosen ? "" : '<option value="">(the usual one)</option>') + d.identities.map((x) => '<option value="' + esc(x.label) + '"' + (x === chosen ? " selected" : "") + ">" + esc(x.label ? x.label + ": " + x.from : x.from) + "</option>").join("");
  q("mentries").innerHTML = d.entries.map((x) => '<label><input type="checkbox" data-mkey="' + esc(x.key) + '"' + (x.found ? " checked" : " disabled") + '></label> <a href="#" data-entry="' + esc(x.key) + '">' + esc(x.name) + "</a> " +
    (x.found ? esc(x.title) : "(gone)") + ' <span class="muted">' + (x.pdf ? "PDF, " + megabytes(x.pdf) : "no PDF") + "</span>").join("<br>");
  for (const a of el.querySelectorAll("[data-entry]")) a.onclick = (e) => { e.preventDefault(); openEntry(a.dataset.entry); };
  const keys = () => [...el.querySelectorAll("[data-mkey]")].filter((c) => c.checked).map((c) => c.dataset.mkey);
  const state = () => {
    const of = d.identities.find((x) => x.label === q("mfrom").value), on = keys(), pdfs = d.entries.filter((x) => x.pdf && on.includes(x.key)), size = pdfs.reduce((s, x) => s + x.pdf, 0);
    q("msigtext").textContent = q("msigned").checked && of ? of.signature || "(no signature to show)" : "";
    q("mpdfinfo").textContent = "(" + pdfs.length + (pdfs.length === 1 ? " PDF, " : " PDFs, ") + megabytes(size) + ")" + (q("mpdfs").checked && size > d.large ? " Large: many mail servers refuse this." : "");
  };
  el.addEventListener("change", state); state();
  if (d.problem) { say("No draft possible yet: " + d.problem); return; }
  save.disabled = p.state !== "open"; // loadProposals sets it later on
  save.onclick = async () => {
    save.disabled = true;
    await proposalPost(p.id, "draft", { to: q("mto").value, subject: q("msubject").value, text: q("mtext").value, keys: keys(), identity: q("mfrom").value, signed: q("msigned").checked,
      bib_in_text: q("mbibtext").checked, bib_file: q("mbibfile").checked, pdfs: q("mpdfs").checked }, say);
    save.disabled = false;
  };
}
function proposalHTML(p) {
  if (p.email) return proposedMailHTML(p);
  const rows = p.rows.map((r, i) => {
    const long = r.field === "abstract" || (r.new || "").length > 80 || (r.old || "").length > 80;
    // A long value (an abstract) gets a wide, tall box: about 90 characters a line, at most 24 lines.
    const lines = Math.min(24, Math.max(4, Math.ceil((r.new || "").length / 90) + 1));
    const input = long ? '<textarea rows="' + lines + '" data-v="' + i + '">' + esc(r.new) + "</textarea>" : '<input type="text" data-v="' + i + '" value="' + esc(r.new) + '">';
    const usable = r.key || p.new_entry || p.table;
    if (p.pdf) return proposedPDFRow(p, r, i);
    return "<tr><td><input type=\"checkbox\" data-a=\"" + i + "\"" + (usable && !(r.problems || []).length ? " checked" : "") + (usable ? "" : " disabled") + "></td>" +
      "<td>" + (p.contributor ? '<a href="#" data-author="' + esc(r.key) + '">' + esc(r.key) + "</a>" : p.table ? esc(p.table.title) : r.key ? '<a href="#" data-entry="' + esc(r.key) + '">' + esc(r.key) + "</a>" : p.new_entry ? "new" + (r.asked_key ? " (" + esc(r.asked_key) + ")" : "") : esc(r.asked_key)) + (p.new_entry || p.table ? "" : '<br><span class="muted">' + esc(r.title || "") + "</span>") + "</td>" +
      '<td class="field">' + esc(r.field) + '</td><td class="pold' + (long ? " long" : "") + '">' + (r.old ? esc(r.old) : '<span class="muted">(none)</span>') + '</td><td class="pnew' + (long ? " long" : "") + '">' + input +
      ((r.problems || []).length ? '<div class="pprob">' + r.problems.map(esc).join("<br>") + "</div>" : "") + "</td></tr>";
  }).join("");
  return '<div class="prop" data-id="' + esc(p.id) + '"><div><b>' + esc(p.id) + "</b>" + (p.new_entry ? " <b>new entry</b> @" + esc(p.new_entry.type) + (p.new_entry.alias ? " (" + esc(p.new_entry.alias) + ")" : "") : "") + (p.merge ? " <b>merge</b> " + esc(p.merge.other) + " into " + esc(p.merge.keep) : "") + (p.table ? " <b>rows for</b> " + esc(p.table.title) : "") + (p.contributor ? " <b>contributors</b>" : "") + (p.relation ? " <b>relation</b> (a kind, or none)" : "") + (p.alias ? " <b>alias</b> " + esc(p.alias.alias) : "") + " from " + esc(p.by || p.client) + ", " + esc(new Date(p.created).toLocaleString()) + "<br>" + (p.headline ? "<b>" + esc(p.headline) + "</b>: " : "") + esc(p.reason) + "</div>" +
    (p.evidence ? "<details><summary>Evidence</summary><div style=\"white-space:pre-wrap\">" + esc(p.evidence) + "</div></details>" : "") +
    (p.message ? '<div class="pprob">' + esc(p.message) + "</div>" : "") +
    '<table class="list"><tr><th></th><th>' + (p.table ? "table" : p.contributor ? "contributor" : "entry") + '</th><th>' + (p.table ? "key" : "field") + '</th><th>now</th><th>proposed' + (p.pdf ? "" : " (you may adjust it)") + '</th></tr>' + rows + "</table>" +
    '<div class="pbar"><button class="action" data-do="apply"' + (p.state !== "open" ? " disabled" : "") + '>Apply the ticked rows</button><button class="plain" data-do="reject">Reject all</button><span class="muted pmsg">' + (p.state === "applying" ? "Applying…" : "") + "</span></div></div>";
}
function wireProposal(el) {
  const id = el.dataset.id, say = (m) => { el.querySelector(".pmsg").textContent = m; };
  for (const a of el.querySelectorAll("[data-entry]")) a.onclick = (e) => { e.preventDefault(); openEntry(a.dataset.entry); };
  wireShow(el, say);
  el.querySelector('[data-do="reject"]').onclick = () => proposalPost(id, "reject", null, say);
  el.querySelector('[data-do="apply"]').onclick = () => {
    const rows = [...el.querySelectorAll("[data-a]")].map((c) => ({ accept: c.checked, value: el.querySelector('[data-v="' + c.dataset.a + '"]').value }));
    proposalPost(id, "apply", { rows }, say);
  };
}
async function proposalPost(id, action, body, say) {
  say(action === "draft" ? "Saving the draft…" : action === "apply" ? "Applying…" : action === "undo" ? "Undoing…" : "Rejecting…");
  try {
    const r = await fetch(BASE + "/api/proposal/" + encodeURIComponent(id) + "/" + action, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body || {}) });
    if (!r.ok) { say(await r.text()); return; }
    const d = await awaitSave(await r.json(), say);
    say(d.message || "");
  } catch (e) { lost(e); say(String(e.message || e)); }
  propSig = ""; loadProposals();
}
// ---- suspected errors reported by agents (agent_suspects.go): homework ----
let susSig = "";
async function loadSuspects() {
  let d;
  try { d = await get("/api/suspects", "json"); } catch (e) { return; }
  const sig = JSON.stringify(d.open.map((x) => [x.id, x.evidence.length]));
  if (sig === susSig) return;
  susSig = sig;
  $("suscard").hidden = !d.open.length;
  $("sus").innerHTML = d.open.map((x) => '<div class="sus" data-id="' + esc(x.id) + '"><b>' + esc(x.id) + "</b> " + esc(x.kind) + ": " +
    x.keys.map((k) => '<a href="#" data-entry="' + esc(k) + '">' + esc(k) + "</a>").join(", ") +
    ' <span class="muted">— ' + esc(x.client) + ", " + esc(new Date(x.reported).toLocaleString()) + "</span>" +
    '<div class="sev">' + esc(x.evidence) + "</div>" + (x.suggestion ? '<div class="muted">Suggestion: ' + esc(x.suggestion) + "</div>" : "") +
    (x.note ? '<div class="sev"><b>' + esc(x.note) + "</b></div>" : "") +
    '<div class="pbar">' + '<button class="action" data-sus="ai" title="An LLM of your choice looks into it and proposes a fix (the Dialogue tab)">Ask an LLM to fix it</button>' +
    (x.kind === "duplicate" && x.keys.length === 2 ? '<button class="action" data-sus="merge" title="Propose merging the two (the DBLP-linked or fuller one kept): you confirm it in the proposals above">Propose merge</button>' : "") +
    '<button class="plain" data-sus="fixed">Fixed</button><button class="plain" data-sus="noproblem" title="Remembered: no agent files it again">Not a problem</button><span class="muted smsg"></span></div></div>').join("");
  for (const b of $("sus").querySelectorAll("[data-sus]")) b.onclick = async () => {
    const box = b.closest(".sus"), say = (m) => { box.querySelector(".smsg").textContent = m; };
    const llm = b.dataset.sus === "ai" ? await chooseLLM(b) : "";
    if (llm === null) return;
    try {
      const r = await fetch(BASE + "/api/suspect/" + encodeURIComponent(box.dataset.id) + "/" + b.dataset.sus + (llm ? "?agent=" + encodeURIComponent(llm) : ""), { method: "POST" });
      const m = r.ok ? (await r.json()).message : await r.text();
      if (b.dataset.sus === "ai" || b.dataset.sus === "merge") { say(m); b.disabled = true; if (b.dataset.sus === "merge") { propSig = ""; loadProposals(); } } else { toast(m); susSig = ""; loadSuspects(); }
    } catch (e) { lost(e); say(String(e.message || e)); }
  };
}
// ---- problems with the app reported by agents (agent_app_problems.go) ----
let appSig = "";
async function loadAppProblems() {
  let d;
  try { d = await get("/api/appproblems", "json"); } catch (e) { return; }
  const sig = JSON.stringify(d.open.map((x) => [x.id, (x.more || []).length]));
  if (sig === appSig) return;
  appSig = sig;
  $("appcard").hidden = !d.open.length;
  const line = (label, v) => v ? '<div class="sev"><span class="muted">' + label + ":</span> " + esc(v) + "</div>" : "";
  $("appprobs").innerHTML = d.open.map((x) => '<div class="sus" data-id="' + esc(x.id) + '"><b>' + esc(x.id) + "</b> " + esc(x.summary) +
    ' <span class="muted">— ' + esc(x.client) + ", version " + esc(x.version) + ", " + esc(new Date(x.reported).toLocaleString()) + "</span>" +
    line("Tool", x.tool) + line("Sent", x.sent) + line("Answer", x.answer) + line("Expected", x.expected) + line("Context", x.context) +
    ((x.keys || []).length ? '<div class="sev"><span class="muted">Entries:</span> ' + x.keys.map((k) => '<a href="#" data-entry="' + esc(k) + '">' + esc(k) + "</a>").join(", ") + "</div>" : "") +
    ((x.more || []).length ? '<div class="sev"><span class="muted">Reported again:</span> ' + x.more.map(esc).join("<br>") + "</div>" : "") +
    '<div class="pbar"><button class="plain" data-app="fixed">Fixed</button><button class="plain" data-app="declined">Declined</button><span class="muted smsg"></span></div></div>').join("");
  for (const b of $("appprobs").querySelectorAll("[data-app]")) b.onclick = async () => {
    const box = b.closest(".sus");
    const note = prompt(b.dataset.app === "fixed" ? "Fixed in which version?" : "Why declined?", b.dataset.app === "fixed" ? "{{.Version}}" : "");
    if (note === null) return;
    try {
      const r = await fetch(BASE + "/api/appproblems", { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" },
        body: new URLSearchParams({ id: box.dataset.id, state: b.dataset.app, note }) });
      if (!r.ok) throw new Error(await r.text());
      toast(box.dataset.id + ": " + b.dataset.app + "."); appSig = ""; loadAppProblems();
    } catch (e) { lost(e); box.querySelector(".smsg").textContent = String(e.message || e); }
  };
}
async function loadActions() {
  loadProposals();
  loadSuspects();
  loadAppProblems();
  try { dlg = await get("/api/actions", "json"); } catch (e) { lost(e); return; }
  const d = dlg;
  // Only a question belongs here (Erik, 2026-11-28): what runs is in the Activity tab.
  $("dlgtitle").textContent = d.asking ? d.title : "No question";
  $("dlgstate").textContent = d.asking ? "Waits for your answer (since " + d.since + ")" : "When a task asks something, the question comes here.";
  $("dlgdot").className = "dot " + (d.asking ? "warn" : "ok");
  $("dlgstop").hidden = !d.asking;
  $("dlgopen").hidden = !d.asking;
  $("dlghistcard").hidden = !(d.history && d.history.length);
  $("dlghist").innerHTML = (d.history || []).map((h) => '<tr><td class="year">' + esc(h.at) + "</td><td>" + esc(h.question.replace(/^QUESTION:\s*/, "")) +
    '</td><td class="key">' + esc(h.answer) + "</td></tr>").join("");
  // The question pop-up: opened while the tab is shown; a new question re-uses it; when the
  // job goes on without asking, it waits (Confirm greyed); when the job ends, it says so.
  const key = qKey(d);
  if (current === "dialogue") {
    if (d.asking && (!qOpen || key !== qShown) && (qOpen || !$("overlay").classList.contains("open"))) openQuestion();
    else if (qOpen && !d.asking && !d.running) qEnded(d);
    else if (qOpen && !d.asking && qShown) { qShown = ""; qWaiting(); } // answered (in another tab, too): waits for the job
  }
}
// linkEntries is text, escaped, with each entry key after "entry" a link that opens
// the entry's edit tab (Erik, 2026-11-26). Only after "entry": a contributor's id
// looks the same.
const linkEntries = (t) => esc(t).replace(/(\b[Ee]ntry\s+)(EP-\d{4}(?:-\d\d){5})\b/g,
  (_, pre, key) => pre + '<a href="#" data-edit="' + key + '" title="Edit this entry in an edit tab">' + key + "</a>");
// warnHTML renders a warning: its first line, value lines ("- Current : …") as a small
// table with their notes ("(source: dblp)") under them, other lines as text.
function warnHTML(head, lines) {
  let rows = "", rest = "";
  for (const l of lines) {
    const m = l.match(/^\s*-\s*([^:]{1,24}?)\s*:\s*(.*)$/);
    if (m) rows += '<tr><td class="f"><b>' + esc(m[1]) + "</b></td><td>" + esc(m[2]) + "</td></tr>";
    else if (/^\s*\(.*\)\s*$/.test(l) && rows) rows += '<tr><td></td><td class="muted">' + esc(l.trim()) + "</td></tr>";
    else rest += "<div>" + linkEntries(l.trim()) + "</div>";
  }
  return '<div class="qwarn"><div>' + linkEntries(head) + "</div>" + (rows ? '<table class="qvals">' + rows + "</table>" : "") + rest + "</div>";
}
// The question pop-up, made from the job's question message (d.q: kind, topic, warning,
// text, options with their labels and candidate entries, entries, field, values); the
// output text is never read for it. A line asked for without a message (d.q null) gets a
// text field under the job's last line.
const cap = (t) => (t || "").charAt(0).toUpperCase() + (t || "").slice(1);
// linkVal is a value shown with a question, as a link (in a new tab) where it stands for
// one (a DOI, a URL, a field of field_urls; Erik, 2026-11-27).
const linkVal = (text, link) => link ? '<a href="' + esc(link) + '" target="_blank" rel="noopener">' + esc(text) + "</a>" : esc(text);
// entryHTML lays an entry out as BibTeX ("@type{key," its fields "}"), framed; its notes
// under it, its crossref parent likewise under "Crossref parent:".
function entryHTML(e, framed) {
  if (!e) return "";
  const rows = (e.fields || []).map((f) => '<tr><td class="f">' + esc(f.name) + "</td><td>= {" +
    (f.dblp ? '<a href="#" data-dblpshow="' + esc(f.dblp) + '" title="The record in the local DBLP store">' + esc(f.value) + "</a>" : linkVal(f.value, f.link)) + "},</td></tr>").join("");
  let html = '<div class="qbib">' + (e.key ? "<div>@" + esc(e.type || "misc") + "{" + (e.key_url ? '<a href="' + esc(e.key_url) + '" target="_blank" rel="noopener" title="At dblp.org">' + esc(e.key) + "</a>" : esc(e.key)) + ",</div>" : "") +
    '<table style="margin-left:2ch">' + rows + "</table>" + (e.key ? "<div>}</div>" : "") + "</div>" +
    (e.notes || []).map((n) => '<div class="muted" style="font-size:12.5px">' + esc(n) + "</div>").join("");
  if (e.parent) html += '<div class="qsub" style="font-weight:600;color:var(--text);margin-top:8px">Crossref parent:</div>' + entryHTML(e.parent, false);
  return framed ? '<div class="qframe">' + html + "</div>" : html;
}
const entryCard = (e, title) => (title || e.role ? '<div class="qtext">' + esc(title || e.role) + ":</div>" : "") + entryHTML(e, true);
const warnBox = (w) => { if (!w) return ""; const ls = w.split("\n"); return warnHTML(ls[0], ls.slice(1)); };
const valueOf = (q, role) => (q.values || []).find((v) => v.role === role);
const optKeys = (q) => (q.options || []).map((o) => o.key);
function showQuestion(d, html) {
  qOpen = true;
  qShown = qKey(d);
  popup("Question — " + (d.title || ""), html, false);
  for (const b of $("mbody").querySelectorAll("button[data-qopt]")) b.onclick = () => sendAnswer(b.dataset.qopt);
  const sj = $("qstopjob");
  if (sj) sj.onclick = async () => { try { if (dlg && dlg.job) await fetch(BASE + "/api/job/" + dlg.job + "/stop", { method: "POST" }); } catch (e) {} setTimeout(loadActions, 300); };
  const p = $("qpdf");
  if (p) p.onclick = async () => { try { const r = await fetch(BASE + "/api/qpdf", { method: "POST" }); if (!r.ok) toast("Could not open the PDF (" + r.status + ")."); } catch (e) { lost(e); } };
}
function qKey(d) { return d.asking && d.q ? d.q.id : ""; }
// editHTML: [Edit…] opens a field (prefilled); its value answers opt and then the question
// that asks for the value.
const editHTML = (prefill) => '<div class="qedit" hidden><input id="qeditin" value="' + esc(prefill || "") + '" autocomplete="off"><button class="action" id="qeditok">Use this value</button></div>';
function wireEdit(opt) {
  const btn = $("qeditbtn"); if (!btn) return;
  btn.onclick = () => { $("mbody").querySelector(".qedit").hidden = false; $("qeditin").focus(); $("qeditin").select(); };
  const go = () => { const v = $("qeditin").value.trim(); if (v) sendAnswer(opt, v); };
  $("qeditok").onclick = go;
  $("qeditin").onkeydown = (e) => { if (e.key === "Enter") go(); };
}
// fieldIconHTML: an entry's field link with its icon (settings: field_urls), shown where it
// has no PDF and no source to download one from (Erik, 2026-11-27).
const fieldIconHTML = (l) => '<a class="fieldicon" href="' + esc(l.u) + '" target="_blank" rel="noopener" title="' + esc(l.f) + ": " + esc(l.u) + '">' +
  (/^(https?:|data:image\/)/.test(l.i) ? '<img src="' + esc(l.i) + '" width="14" height="14" alt="' + esc(l.f) + '">' : esc(l.i)) + "</a>";
// qPDFIcon: a PDF icon that opens the PDF the question is about (q.pdf).
const qPDFIcon = (q) => q.pdf ? ' <button class="pdf" id="qpdf" title="Open the PDF to look" style="vertical-align:middle">' + PDFICON + "</button>" : "";
// stopButton: Stop answers "q" where the question takes it, else stops the job (the pop-up
// covers the tab's own Stop button).
const stopButton = (q) => optKeys(q).includes("q") ? '<button class="action danger" data-qopt="q" title="Stop the job">Stop</button>'
                                                  : '<button class="action danger" id="qstopjob" title="Stop the job, as Ctrl-C does">Stop</button>';
function openQuestion() {
  const d = dlg;
  if (!d || !d.asking) return;
  const q = d.q;
  if (!q) return;
  const keys = optKeys(q), has = (k) => keys.includes(k);
  const label = (k) => { const o = (q.options || []).find((x) => x.key === k); return o && o.label ? o.label : k; };
  const entries = q.entries || [];
  const cur = valueOf(q, "current"), chal = valueOf(q, "challenger");
  // A name pair: each name with its buttons, everywhere (a name form) or for this entry only.
  if (q.topic === "name_pair") {
    showQuestion(d, warnBox((q.warning || "").split("\n")[0]) +
      '<div class="qtext">Which name?</div><div class="qopts">' +
      '<div class="qrow"><div><span class="qlabel">Current</span><div class="qbib" style="font-size:13.5px">' + esc(cur ? cur.value : "") + '</div></div><span style="flex:1"></span>' +
        '<button class="plain" data-qopt="Y" title="Keep it, and map the other name to it in every entry">Keep everywhere</button><button class="plain" data-qopt="y" title="Keep it in this entry only">Keep here</button></div>' +
      '<div class="qrow"><div><span class="qlabel">Challenger</span><div class="qbib" style="font-size:13.5px">' + esc(chal ? chal.value : "") + '</div></div><span style="flex:1"></span>' +
        '<button class="plain" data-qopt="N" title="Take it, and map the current name to it in every entry">Take everywhere</button><button class="plain" data-qopt="n" title="Take it in this entry only">Take here</button></div></div>' +
      '<div class="muted" style="font-size:13px;margin:-2px 0 6px">Everywhere: remembered as a name form, for all entries. Here: this entry only.</div>' +
      '<div class="qactions"><button class="plain" id="qeditbtn" title="Type the canonical name: both names are mapped to it">Edit…</button>' +
      '<button class="plain" data-qopt="d" title="These are two different people: never ask again">Different people</button><span style="flex:1"></span>' + stopButton(q) + "</div>" +
      editHTML(cur ? cur.value : ""));
    wireEdit("e");
    return;
  }
  // Two PDFs of an entry (pdf_choice.go): each with its own button, laid out as a proposed
  // PDF is (pdfSideHTML).
  if (q.topic === "pdf_choice") {
    const pdfs = q.pdfs || [], side = (i, ans) => '<div style="flex:1;min-width:0"><span class="qlabel">' + esc((pdfs[i] || {}).role || "") + "</span>" +
      '<div style="font-size:13.5px;margin:4px 0 8px">' + pdfSideHTML(pdfs[i], pdfs[i] && pdfs[i].path ? "qpdf/" + i : "") + "</div>" +
      '<button class="plain" data-qopt="' + ans + '">' + esc(cap(label(ans))) + "</button></div>";
    showQuestion(d, (entries[0] ? entryCard(entries[0], "For entry") : "") + warnBox(q.warning) +
      '<div class="qopts" style="display:flex;gap:24px;margin:8px 0">' + side(0, "k") + side(1, "t") + "</div>" +
      '<div class="qactions"><span style="flex:1"></span>' + stopButton(q) + "</div>");
    wireShow($("mbody"));
    return;
  }
  // A field challenge: the entry, a choice between the current and the challenging value,
  // for this entry or (when offered) all; Edit; further options; the challenging entry below.
  if (q.topic === "field_challenge") {
    const current = entries.find((e) => e.role === "Current entry"), challenging = entries.find((e) => e.role === "Challenging entry");
    const extra = keys.filter((o) => !["y", "n", "Y", "N", "e", "q", "s", "S"].includes(o));
    const forAll = has("Y") && has("N");
    const radio = (name, ans, v) => v ? '<label><input type="radio" name="qopt" value="' + ans + '"><div><span class="qlabel">' + name + '</span><div class="qbib" style="font-size:13.5px">' + linkVal(v.value, v.link) + "</div>" +
      (v.note ? '<div class="muted" style="font-size:12.5px">' + esc(v.note) + "</div>" : "") + "</div></label>" : "";
    showQuestion(d, (current && current.type ? entryCard(current, "For entry") : warnBox(q.warning)) +
      '<div class="qtext">Select as ' + esc(q.field) + ':</div><div class="qopts">' + radio("Current", "y", cur) + radio("Challenger", "n", chal) + "</div>" +
      (forAll ? '<label class="muted" style="display:block;margin:2px 0 8px;font-size:13px"><input type="checkbox" id="qforall"> for all entries (remembered: the other value is mapped to this one everywhere)</label>' : "") +
      '<div class="qactions"><button class="action" id="qconfirm" disabled>Confirm</button>' +
      (has("e") ? '<button class="plain" id="qeditbtn" title="Type the value to use">Edit…</button>' : "") +
      extra.map((o) => '<button class="plain" data-qopt="' + esc(o) + '">' + esc(cap(label(o))) + "</button>").join("") +
      '<span style="flex:1"></span>' + stopButton(q) + "</div>" + editHTML(cur ? cur.value : "") +
      (challenging && challenging.type ? '<div class="qtext" style="margin-top:18px">From challenging entry:</div>' + entryHTML(challenging, true) : ""));
    const cb = $("qconfirm");
    for (const r of $("mbody").querySelectorAll('input[name="qopt"]')) r.onchange = () => { cb.disabled = false; };
    cb.onclick = () => {
      const r = $("mbody").querySelector('input[name="qopt"]:checked');
      if (r) sendAnswer($("qforall") && $("qforall").checked ? r.value.toUpperCase() : r.value);
    };
    wireEdit("e");
    return;
  }
  // Versions of one work: under each entry what it is, as radios; the two rows are linked
  // (the one a choice implies for the other entry is chosen with it; Erik, 2026-12-08);
  // the pair the entry types suggest is preselected.
  if (q.topic === "relation") {
    const opts = (q.options || []).filter((o) => o.first), side = ["first", "second"];
    const nouns = (i) => [...new Set(opts.map((o) => o[side[i]]))];
    const row = (i) => '<div class="qtext" style="margin:6px 0 2px">This entry is the:</div><div class="qopts" style="display:flex;flex-wrap:wrap;gap:4px 14px;margin-bottom:12px">' +
      nouns(i).map((n) => '<label style="display:inline-flex;gap:5px;align-items:center;padding:2px 0"><input type="radio" name="qrel' + i + '" value="' + esc(n) + '">' + esc(n) + "</label>").join("") + "</div>";
    showQuestion(d, warnBox(q.warning) + entries.slice(0, 2).map((e, i) => entryCard(e) + row(i)).join("") +
      '<div class="qactions"><button class="action" id="qconfirm" disabled>Confirm</button><span class="muted" id="qrelhint" style="font-size:13px"></span><span style="flex:1"></span>' + stopButton(q) + "</div>");
    const pick = (i) => { const r = $("mbody").querySelector('input[name="qrel' + i + '"]:checked'); return r ? r.value : ""; };
    const set = (i, n) => { for (const r of $("mbody").querySelectorAll('input[name="qrel' + i + '"]')) r.checked = r.value === n; };
    const update = () => {
      const o = opts.find((x) => x.first === pick(0) && x.second === pick(1));
      $("qconfirm").disabled = !o;
      $("qrelhint").textContent = o && o.suggested ? "suggested by the entry types" : "";
      return o;
    };
    for (const i of [0, 1]) for (const r of $("mbody").querySelectorAll('input[name="qrel' + i + '"]')) r.onchange = () => {
      const fits = opts.filter((x) => x[side[i]] === r.value);
      if (!fits.some((x) => x[side[1 - i]] === pick(1 - i))) set(1 - i, fits.length === 1 ? fits[0][side[1 - i]] : "");
      update();
    };
    const sug = opts.find((o) => o.suggested);
    if (sug) { set(0, sug.first); set(1, sug.second); update(); }
    $("qconfirm").onclick = () => { const o = update(); if (o) sendAnswer(o.key); };
    return;
  }
  // What it is about: the warning, the entries, the values.
  let html = warnBox(q.warning) + entries.map((e) => entryCard(e)).join("");
  if (q.values && q.values.length) html += '<table class="qvals" style="margin-bottom:8px">' + q.values.map((v) => '<tr><td class="f"><b>' + esc(cap(v.role)) + "</b></td><td>" + linkVal(v.value, v.link) +
    (v.note ? ' <span class="muted">(' + esc(v.note) + ")</span>" : "") + "</td></tr>").join("") + "</table>";
  // A typed answer (options, when given, as buttons besides).
  if (q.kind === "text") {
    showQuestion(d, html + '<div class="qtext">' + esc(q.text || "Your answer?") + "</div>" +
      '<div class="qactions"><input id="qtextin" placeholder="Your answer" autocomplete="off"><button class="action" id="qconfirm">Confirm</button>' +
      (q.options || []).map((o) => '<button class="plain" data-qopt="' + esc(o.key) + '">' + esc(cap(o.label || o.key)) + "</button>").join("") +
      '<button class="action danger" id="qstoptext" title="Stop the job">Stop</button></div>');
    $("qstoptext").onclick = () => { qWaiting(); $("dlgstop").onclick(); };
    const t = $("qtextin"); t.focus();
    t.onkeydown = (e) => { if (e.key === "Enter") sendAnswer("", t.value); };
    $("qconfirm").onclick = () => sendAnswer("", t.value);
    return;
  }
  // A yes/no question: two buttons, named after what they do where the question says.
  if (keys.every((k) => ["y", "n", "q", "v"].includes(k)) && has("y") && has("n")) {
    const merge = q.topic === "merge";
    showQuestion(d, html + '<div class="qtext">' + esc(q.text) + "</div>" +
      '<div class="qactions"><button class="action" data-qopt="y">' + (merge ? "Merge" : esc(cap(label("y")))) + '</button><button class="plain" data-qopt="n">' + (merge ? "Keep" : esc(cap(label("n")))) + "</button>" +
      (has("v") ? '<button class="plain" data-qopt="v" title="Not doubles, but versions of one work (a preprint, an extended or journal version, …): choose which, next">Versions of one work…</button>' : "") +
      '<span style="flex:1"></span>' + stopButton(q) + "</div>");
    return;
  }
  // A choice: candidates (with their entries) or labelled options as radio buttons; "none"
  // (0), "enter key manually" (k: Lookup) and Stop as buttons of their own.
  const candidate = q.topic === "dblp_candidate" || q.topic === "library_candidate";
  const noneOpt = candidate && has("0") ? "0" : "", keyOpt = q.topic === "dblp_candidate" && has("k") ? "k" : "";
  // A harvested entry may be a version of a candidate (v<N>: a report, an arXiv copy, …):
  // a button for the selected candidate, not radios of their own.
  const versionOpt = q.topic === "library_candidate" && keys.some((k) => /^v\d+$/.test(k));
  const radios = (q.options || []).filter((o) => o.key !== "q" && o.key !== noneOpt && o.key !== keyOpt && !/^v\d+$/.test(o.key));
  const single = radios.length === 1 && radios[0].entry && q.topic === "dblp_candidate";
  html += '<div class="qtext">' + (single ? "Possible DBLP entry match:" : esc(q.text || "Your answer?")) + qPDFIcon(q) + "</div>" +
    '<div class="qopts">' + radios.map((o) => '<label><input type="radio" name="qopt" value="' + esc(o.key) + '"' + (single ? " checked" : "") + '><div style="flex:1">' +
      (o.entry ? entryHTML(o.entry, false) : '<span class="qlabel">' + esc(cap(o.label || o.key)) + "</span>") +
      (o.value ? ' <input class="qval" data-for="' + esc(o.key) + '" placeholder="' + esc(cap(o.value)) + '" autocomplete="off" style="width:min(420px,90%);margin-top:4px;font:13px ui-monospace, Menlo, monospace;padding:4px 8px;border:1px solid var(--border);border-radius:6px;background:var(--card);color:var(--text)">' : "") + "</div></label>").join("") + "</div>" +
    '<div class="qactions">' + (radios.length ? '<button class="action" id="qconfirm"' + (single ? "" : " disabled") + ">Confirm</button>" : "") +
    (versionOpt ? '<button class="plain" id="qversion" disabled title="Not the same publication, but versions of one work (a technical report, an arXiv copy, a journal version, …): added as its own entry, and you choose which, next">Version of the selected…</button>' : "") +
    (keyOpt ? '<button class="plain" id="qlookup" title="Find the key in the local DBLP data">Lookup</button>' : "") +
    (noneOpt ? '<button class="plain" data-qopt="0">' + esc(cap(label("0"))) + "</button>" : "") +
    '<span style="flex:1"></span>' + stopButton(q) + "</div>";
  showQuestion(d, html);
  const confirmBtn = $("qconfirm");
  if (confirmBtn) {
    for (const r of $("mbody").querySelectorAll('input[name="qopt"]')) r.onchange = () => { confirmBtn.disabled = false; if ($("qversion")) $("qversion").disabled = false; };
    if ($("qversion")) $("qversion").onclick = () => { const r = $("mbody").querySelector('input[name="qopt"]:checked'); if (r) sendAnswer("v" + r.value, ""); };
    for (const v of $("mbody").querySelectorAll("input.qval")) v.onfocus = () => { $("mbody").querySelector('input[name="qopt"][value="' + v.dataset.for + '"]').checked = true; confirmBtn.disabled = false; };
    confirmBtn.onclick = () => {
      const r = $("mbody").querySelector('input[name="qopt"]:checked');
      if (!r) return;
      const v = $("mbody").querySelector('input.qval[data-for="' + r.value + '"]');
      if (v && !v.value.trim()) { v.focus(); return; }
      sendAnswer(r.value, v ? v.value.trim() : "");
    };
  }
  if ($("qlookup")) $("qlookup").onclick = () => openLookup(keyOpt, entries[0]);
}
// The Lookup pop-up: finds a DBLP key in the local DBLP data; "Use" answers the question
// with "enter key manually" and then with that key.
function openLookup(keyOpt, entry, onUse) {
  const field = (name) => { const f = ((entry && entry.fields) || []).find((x) => x.name === name); return f ? f.value.replace(/[{}]/g, "") : ""; };
  const title = field("title"), firstAuthor = (field("author").split(" and ")[0] || "").trim();
  const authorDblp = firstAuthor.includes(",") ? firstAuthor.split(",").slice(1).join(",").trim() + " " + firstAuthor.split(",")[0].trim() : firstAuthor;
  popup("Lookup a DBLP key", '<div class="line"><input id="lkq" style="flex:1;min-width:260px" placeholder="title (whole), or a DBLP key" value="' + esc(title) + '">' +
    '<input id="lka" style="width:220px" placeholder="author as in DBLP (optional)" value=""></div>' +
    '<div class="line"><button class="action" id="lkgo">Search</button><button class="plain" id="lkauthor">Search by ' + esc(authorDblp || "author") + '</button>' +
    '<span style="flex:1"></span><button class="plain" id="lkback">' + (onUse ? "Close" : "Back to the question") + "</button></div>" +
    '<div class="muted" style="font-size:13px">A title is looked up whole (as the matching does); with an author, the words of the title filter their entries.</div>' +
    '<div id="lkres" style="margin-top:12px"></div>', false);
  qOpen = true;
  for (const i of $("mbody").querySelectorAll("input")) { i.style.font = "14px ui-monospace, Menlo, monospace"; i.style.padding = "6px 8px"; i.style.border = "1px solid var(--border)"; i.style.borderRadius = "6px"; i.style.background = "var(--card)"; i.style.color = "var(--text)"; }
  const search = async () => {
    $("lkres").innerHTML = '<p class="muted">Searching…</p>';
    const p = new URLSearchParams({ q: $("lkq").value.trim(), author: $("lka").value.trim() });
    let list = [];
    try { list = await get("/api/dblpsearch?" + p, "json"); } catch (e) { lost(e); }
    $("lkres").innerHTML = list.length ? '<div class="qopts">' + list.map((r) => '<label style="cursor:default"><div style="flex:1"><span class="qlabel key">' + esc(r.key) +
      "</span> (" + esc(r.fields.entrytype || "") + ')<div class="qbib"><table>' +
      Object.entries(r.fields).filter(([f]) => f !== "entrytype").map(([f, v]) => '<tr><td class="f">' + esc(f) + "</td><td>= {" + esc(v) + "},</td></tr>").join("") +
      '</table></div></div><button class="action" data-use="' + esc(r.key) + '">' + (onUse ? "Add to library" : "Use") + "</button></label>").join("") + "</div>"
      : '<p class="muted">Nothing found.' + ($("lka").value.trim() ? "" : " Try with the author, or part of the key.") + "</p>";
    for (const b of $("lkres").querySelectorAll("button[data-use]")) b.onclick = () => {
      if (onUse) { onUse(b.dataset.use); return; } // the Add section: the key into its field
      sendAnswer(keyOpt, b.dataset.use);
    };
  };
  $("lkgo").onclick = search;
  $("lkauthor").onclick = () => { $("lka").value = authorDblp; search(); };
  $("lkq").onkeydown = (e) => { if (e.key === "Enter") search(); };
  $("lka").onkeydown = (e) => { if (e.key === "Enter") search(); };
  $("lkback").onclick = () => { if (onUse) { closePopup(); return; } qShown = ""; openQuestion(); };
  search();
}
// qWaiting greys the pop-up's Confirm while the job takes the answer (the pop-up stays).
function qWaiting() {
  const b = $("qconfirm");
  if (b) { b.disabled = true; b.textContent = "Waiting for the job…"; }
  for (const el of $("mbody").querySelectorAll("input, .qactions button")) el.disabled = true;
}
// qEnded: the job ended while the pop-up was open.
function qEnded(d) {
  qShown = "";
  const b = $("qconfirm");
  if ((b && b.dataset.ended) || $("qclose")) return; // said once (a choice question has no Confirm button)
  $("mbody").insertAdjacentHTML("beforeend", '<div class="qwarn" style="margin-top:12px">The job ended' + (d.code ? " with code " + d.code : "") +
    '. Its report is in the Activity tab.</div><div class="qactions"><button class="action" id="qclose">Close</button></div>');
  if (b) { b.dataset.ended = "1"; b.textContent = "Done"; }
  $("qclose").onclick = () => { qOpen = false; closePopup(); };
}
// sendAnswer answers the question shown: a choice, with the value that goes with it, or a
// text. It names the question: one answered already (in another tab) is refused.
async function sendAnswer(choice, text) {
  const d = dlg;
  if (!d || !d.q) return;
  const id = qShown; // the question in the pop-up, not one that came meanwhile
  qWaiting();
  try {
    const r = await fetch(BASE + "/api/job/" + d.job + "/answer", { method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ question: id, choice: choice || "", text: text || "" }) });
    if (!r.ok) { toast(await r.text()); qShown = ""; } // not taken: shown again when it is still open
  } catch (e) { lost(e); }
  setTimeout(loadActions, 400);
}
$("dlgopen").onclick = openQuestion;
// DBLP Lookup: an entry found in the local DBLP cache is added to the library (with its parent).
$("dblplookup").onclick = () => openLookup(null, null, (key) => startAction("add_dblp", [key]));
$("dlgstop").onclick = async () => { try { if (dlg && dlg.job) await fetch(BASE + "/api/job/" + dlg.job + "/stop", { method: "POST" }); } catch (e) {} setTimeout(loadActions, 300); };
// startAction starts an action (with what it is given) and shows the Actions tab.
async function startAction(action, given) {
  try {
    const r = await fetch(BASE + "/api/actions/start", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action, given: given || [] }) });
    if (!r.ok) { alert(await r.text()); return false; }
  } catch (e) { lost(e); return false; }
  closePopup();
  showTab("activity");
  setTimeout(loadActions, 300);
  return true;
}
// chooseLLM asks which LLM to ask, in a menu at the button: those that can be asked now, each
// with what is left of its limits (Erik, 2026-12-16). Gives its id; "" for none (the choice
// named by "without", if any); null when nothing was chosen.
function chooseLLM(button, without) {
  return new Promise((resolve) => {
    const old = document.querySelector(".llms");
    if (old) old.done(null);
    const menu = document.createElement("div");
    menu.className = "llms"; menu.setAttribute("role", "menu");
    const outside = (e) => { if (!menu.contains(e.target)) menu.done(null); };
    const keys = (e) => {
      const items = [...menu.querySelectorAll("button:enabled")], at = items.indexOf(document.activeElement);
      if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); menu.done(null); button.focus(); }
      else if (items.length && (e.key === "ArrowDown" || e.key === "ArrowUp")) { e.preventDefault(); items[(at + (e.key === "ArrowDown" ? 1 : items.length - 1) + items.length) % items.length].focus(); }
    };
    menu.done = (id) => {
      menu.remove(); resolve(id);
      document.removeEventListener("mousedown", outside, true); document.removeEventListener("keydown", keys, true); window.removeEventListener("scroll", scrolled, true);
    };
    const scrolled = (e) => { if (!menu.contains(e.target)) menu.done(null); };
    const place = () => {
      const b = button.getBoundingClientRect(), m = menu.getBoundingClientRect();
      menu.style.left = Math.max(8, Math.min(b.left, innerWidth - m.width - 8)) + "px";
      menu.style.top = (b.bottom + 4 + m.height > innerHeight - 8 ? Math.max(8, b.top - m.height - 4) : b.bottom + 4) + "px";
    };
    const limit = (l, kept) => {
      const t = l.resets ? new Date(l.resets) : null;
      const when = t ? (kept ? ", kept for your own work until " : ", resets ") + t.toLocaleString([], t - Date.now() < 864e5 ? { hour: "2-digit", minute: "2-digit" } : { weekday: "short", hour: "2-digit", minute: "2-digit" }) : "";
      return esc(l.name) + " " + l.left + "% left" + esc(when || (kept ? ", kept for your own work" : ""));
    };
    menu.innerHTML = '<div class="muted">Looking which LLMs can be asked…</div>';
    document.body.appendChild(menu); place();
    document.addEventListener("mousedown", outside, true); document.addEventListener("keydown", keys, true); window.addEventListener("scroll", scrolled, true);
    get("/api/ai/agents", "json").then((d) => {
      menu.innerHTML = (d.agents.length ? "" : '<div class="muted">No LLM can be asked now.</div>') +
        d.agents.map((a) => '<button role="menuitem" data-id="' + esc(a.id) + '"' + (a.kept ? " disabled" : "") + "><b>" + esc(a.name) + "</b>" +
          ((a.limits || []).map((l) => "<span>" + limit(l, l.name === a.kept) + "</span>").join("") || "<span>what is left of its limits is not known</span>") + "</button>").join("") +
        (without ? '<button role="menuitem" data-id="">' + esc(without) + "</button>" : "");
      for (const b of menu.querySelectorAll("button")) b.onclick = (e) => { e.stopPropagation(); menu.done(b.dataset.id); };
      place();
      const first = menu.querySelector("button:enabled");
      if (first && menu.isConnected) first.focus();
    }).catch((e) => { menu.done(null); lost(e); });
  });
}
for (const b of document.querySelectorAll("[data-action]")) b.onclick = async () => {
  let action = b.dataset.action, given = [];
  if ("llm" in b.dataset) {
    const llm = await chooseLLM(b, "No LLM: only what the page finder places");
    if (llm === null) return;
    if (llm) { action += "_ai"; given = [llm]; }
  }
  try {
    const r = await fetch(BASE + "/api/actions/start", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action, given, from: "tasks" }) });
    if (!r.ok) { alert(await r.text()); return; }
  } catch (e) { lost(e); }
  showTab("activity");
  setTimeout(loadActions, 300);
};
for (const b of document.querySelectorAll("[data-plugin]:not([data-pkey])")) b.onclick = async () => {
  if (b.dataset.choose) { openChoose(b.dataset.plugin, b.dataset.task); return; }
  try {
    const r = await fetch(BASE + "/api/actions/plugin", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ plugin: b.dataset.plugin, task: b.dataset.task }) });
    if (!r.ok) { alert(await r.text()); return; }
  } catch (e) { lost(e); }
  showTab("activity");
};
// ---- a plugin's task of choosing (Zotero's Subscribe): a table of the rows the plugin
// lists, a tick per choice up front; at most one ticked per row (a tick clears the others,
// a ticked one clicked clears itself); a choice's warning shown when it is ticked ----
async function openChoose(plugin, task) {
  const url = "/api/pluginchoose?plugin=" + encodeURIComponent(plugin) + "&task=" + encodeURIComponent(task);
  popup(plugin + ": " + task, '<p class="muted">Asking ' + esc(plugin) + "…</p>");
  let d;
  try { d = await get(url, "json"); } catch (e) { popup(plugin + ": " + task, '<p class="muted">' + esc(e.message || e) + "</p>"); return; }
  const rows = d.rows || [], cs = d.choices || [], icons = d.icons || {}, titles = d.titles || {};
  const tip = (c) => esc(titles[c] || c);
  let html = (d.title ? '<p class="muted">' + esc(d.title) + "</p>" : "") + '<table class="list choose"><tr>' +
    cs.map((c) => '<th class="chc" title="' + tip(c) + '">' + esc(icons[c] || c) + "</th>").join("") + "<th></th></tr>", group = null;
  rows.forEach((r, i) => {
    if (r.group && r.group !== group) { group = r.group; html += '<tr><td colspan="' + (cs.length + 1) + '"><b>' + esc(group) + "</b></td></tr>"; }
    html += "<tr>" + cs.map((c) => '<td class="chc"><input type="checkbox" title="' + tip(c) + '" data-row="' + i + '" data-c="' + esc(c) + '"' + (r.choice === c ? " checked" : "") + "></td>").join("") +
      "<td>" + esc(r.label || r.id) + ' <span class="muted cwarn" data-row="' + i + '"></span></td></tr>';
  });
  html += '</table><div class="line"><button class="action" id="chsave">Save</button><span class="muted" id="chmsg"></span></div>';
  popup(plugin + ": " + task, html);
  const box = $("mbody");
  const warn = (i) => { const w = rows[i].warn || {}; box.querySelector('.cwarn[data-row="' + i + '"]').textContent = rows[i].choice && w[rows[i].choice] ? "⚠ " + w[rows[i].choice] : ""; };
  rows.forEach((r, i) => warn(i));
  for (const cb of box.querySelectorAll("input[data-row]")) cb.onchange = () => {
    const i = +cb.dataset.row;
    rows[i].choice = cb.checked ? cb.dataset.c : "";
    for (const o of box.querySelectorAll('input[data-row="' + i + '"]')) if (o !== cb) o.checked = false;
    warn(i);
  };
  $("chsave").onclick = async () => {
    const say = (m) => { $("chmsg").textContent = m; };
    say("Saving…");
    try {
      const r = await fetch(BASE + url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ rows: rows.map((x) => ({ id: x.id, choice: x.choice || "" })) }) });
      if (!r.ok) { say(await r.text()); return; }
      const res = await r.json();
      say(res.message || "Saved.");
      toast(res.message || "Saved.");
      renderPluginGroups();
    } catch (e) { lost(e); say(String(e.message || e)); }
  };
}
// ---- Search DBLP: the local DBLP store, only what a search finds (it is not in memory).
// 200 at a time, "Show more" for the next; ticks are queued (dblpAdds) and turn green ----
let dblpState = { q: "", records: [], more: false, note: "" }, dblpTimer = 0;
async function addDblp(key) {
  try {
    const r = await fetch(BASE + "/api/dblpfind", { method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ dblp: key }) });
    if (!r.ok) throw new Error(await r.text());
    return await r.json();
  } catch (e) { lost(e); alert(e.message || e); return null; }
}
const dblpPending = (r) => r.adding === "adding" || r.adding === "queued";
function dblpRows(d) {
  if (!d.records.length) return '<p class="muted">' + esc(d.note || "Nothing found.") + "</p>";
  return '<div class="card">' + (d.note ? '<p class="muted">' + esc(d.note) + "</p>" : "") +
    '<p class="muted" style="margin:0 0 6px">' + d.records.length + (d.more ? "+" : "") + " found</p>" +
    '<table class="list"><tr><th></th><th>Title</th><th>Authors</th><th>Venue</th><th>Year</th><th>DBLP</th></tr>' +
    d.records.map((r) => '<tr data-dblprow="' + esc(r.dblp) + '"><td style="width:28px">' +
      (r.library_key ? '<span class="tick on" title="In the library: ' + esc(r.library_key) + '">✓</span>'
        : dblpPending(r) ? '<span class="tick kept" title="' + (r.adding === "queued" ? "Queued: added after the ones before it" : "Being added") + '">✓</span>'
        : '<span class="tick" data-dblptick="' + esc(r.dblp) + '" title="' + esc(r.adding || "Tick to add it to the library") + '">✓</span>') +
      "</td><td>" + (r.library_key ? '<a href="#" data-entry="' + esc(r.library_key) + '">' + esc(r.title) + "</a>" : esc(r.title)) +
      '</td><td>' + esc(r.authors) + "</td><td>" + esc(r.venue) + '</td><td class="num">' + esc(r.year) +
      '</td><td><a href="#" data-dblp="' + esc(r.dblp) + '">' + esc(r.dblp) + "</a></td></tr>").join("") +
    "</table>" + (d.more ? '<p><button class="plain" id="dblpmore">Show more</button></p>' : "") + "</div>";
}
function showDblp() {
  $("dblpresults").innerHTML = dblpRows(dblpState);
  const more = $("dblpmore");
  if (more) more.onclick = async () => {
    more.disabled = true; more.textContent = "Loading…";
    try {
      const d = await get("/api/dblpfind?q=" + encodeURIComponent(dblpState.q) + "&from=" + dblpState.records.length, "json");
      dblpState.records = dblpState.records.concat(d.records); dblpState.more = d.more;
      showDblp();
    } catch (e) { lost(e); more.disabled = false; more.textContent = "Show more"; }
  };
  clearTimeout(dblpTimer);
  if (dblpState.records.some(dblpPending)) dblpTimer = setTimeout(refreshDblp, 2000); // until added
}
async function refreshDblp() { // the ticked ones again (the rest does not change)
  const keys = dblpState.records.filter((r) => dblpPending(r) || r.adding).map((r) => r.dblp);
  if (!keys.length) return;
  try {
    const d = await get("/api/dblpfind?keys=" + encodeURIComponent(keys.join(",")), "json");
    const now = Object.fromEntries(d.records.map((r) => [r.dblp, r]));
    dblpState.records = dblpState.records.map((r) => now[r.dblp] || r);
    const y = window.scrollY; showDblp(); window.scrollTo(0, y);
  } catch (e) { lost(e); dblpTimer = setTimeout(refreshDblp, 4000); }
}
$("dblpform").onsubmit = async (e) => {
  e.preventDefault();
  const q = $("dblpq").value.trim();
  if (!q) return;
  $("dblpresults").innerHTML = '<p class="muted">Searching…</p>';
  try { const d = await get("/api/dblpfind?q=" + encodeURIComponent(q), "json"); dblpState = { q, records: d.records, more: d.more, note: d.note || "" }; showDblp(); }
  catch (err) { lost(err); $("dblpresults").innerHTML = '<p class="muted">' + esc(err.message || err) + "</p>"; }
};
$("dblpresults").addEventListener("click", async (e) => {
  const t = e.target.closest("[data-dblptick]");
  if (!t) return;
  e.stopPropagation();
  const key = t.dataset.dblptick, rec = dblpState.records.find((r) => r.dblp === key);
  t.className = "tick kept"; t.removeAttribute("data-dblptick"); t.title = "Queued";
  if (rec) rec.adding = "queued";
  const d = await addDblp(key);
  if (rec) { rec.adding = d ? (d.adding || "") : ""; if (d && d.library_key) rec.library_key = d.library_key; }
  clearTimeout(dblpTimer); dblpTimer = setTimeout(refreshDblp, 1000);
});
onShow.dblp = () => $("dblpq").focus();
onShow.dialogue = loadActions;
every("dialogue", 1000, loadActions);

// ---- The Activity tab: a task (the one that runs, or the last; or one clicked in the
// list), what started it and its progress fixed at the top; its own report below, which
// starts empty for each task (Erik, 2026-11-28); its result and warnings, and the tasks so
// far, beside it. ----
// awaitSave: a save that waits for the running task (queued) says so, and is asked for
// its outcome every two seconds until it ran; the form keeps its values meanwhile.
async function awaitSave(d, say) {
  while (d.queued) {
    say(d.message);
    await new Promise((res) => setTimeout(res, 2000));
    let s;
    try { s = await get("/api/saved/" + d.queued, "json"); }
    catch (e) {
      if (String(e.message).startsWith("404")) return { message: "The service no longer knows this save (it restarted?): see the Activity tab, and reload the form." };
      lost(e); continue;
    }
    if (s.done) return s;
    d = Object.assign({}, d, { message: s.message });
  }
  return d;
}
// sourceOf is where an activity came from, short (the Tasks so far list).
const sourceOf = (j) => j.from === "web UI" ? "web UI" : j.from === "service" ? "service" : j.from === "Tasks tab" ? "web UI, Tasks tab" : j.from;
const triggerOf = (j) => j.from === "web UI" ? "the web UI" : j.from === "service" ? "the service" : j.from === "Tasks tab" ? "the Tasks tab" : j.from;
let actSel = "", actShown = "", actNext = -1, actCurrent = ""; // actSel: a task clicked ("" follows the current one)
let serviceWork = ""; // what the service does without a task (loading the library, the lists): the state poll sets it
function stateOf(x) { return x.waiting ? "Waiting: runs when the running task ends" : !x.ended ? (x.question ? "Waits for your answer (Dialogue tab)" : "Running") : x.status && x.status.state === "stopped" ? "Stopped" : x.exit ? "Ended with code " + x.exit : "Done"; }
async function loadActivity() {
  let list;
  try { list = await get("/api/jobs", "json"); } catch (e) { lost(e); return; }
  const run = list.find((x) => !x.ended && !x.waiting);
  const j = (actSel && list.find((x) => x.job === actSel)) || run || list[0];
  if (actSel && (!j || j.job !== actSel)) actSel = ""; // no longer kept
  const st = (j && j.status) || {}, live = j && !j.ended && !j.waiting;
  $("acttitle").textContent = j ? j.title : "No task yet";
  $("actstate").textContent = j ? stateOf(j) + " — started from " + triggerOf(j) : "Start one in the Tasks tab.";
  $("actdot").className = "dot " + (j && j.waiting ? "warn" : !live ? "ok" : j.question ? "warn" : "busy");
  if (!live && !actSel && serviceWork) { // the service at work without a task: what the light shows
    $("acttitle").textContent = serviceWork + "…";
    $("actstate").textContent = "The service does this itself" + (j ? "; the last task: " + j.title + " (" + stateOf(j) + ")" : "");
    $("actdot").className = "dot busy";
  }
  $("actstop").hidden = !live;
  $("actstop").dataset.job = live ? j.job : "";
  $("actanswer").hidden = !(live && j.question);
  $("actback").hidden = !actSel;
  const of = live && st.of > 0 ? st.of : 0;
  $("actbar").hidden = !of;
  if (of) {
    const pct = Math.min(100, Math.floor(100 * st.n / of));
    $("actbarfill").style.width = pct + "%";
    $("actbartext").textContent = pct + "% (" + st.n.toLocaleString() + " of " + of.toLocaleString() + ")";
  }
  $("actstep").hidden = !(live && (st.step || st.item || st.progress));
  $("dlgstep").textContent = st.step || "—";
  $("dlgsub").textContent = st.item ? (st.of ? st.n + " of " + st.of + ": " : "") + st.item : "—";
  $("dlgnow").textContent = st.progress || "—";
  // Every activity, with its source first (next to the time): the web UI, a command line, an agent (which), the service.
  $("actjobs").innerHTML = list.map((x) => '<tr data-job="' + esc(x.job) + '" class="' + (j && x.job === j.job ? "sel" : "") + '" title="Show its report">' +
    '<td><span class="year">' + esc(new Date(x.started).toLocaleTimeString()) + '</span> <span class="src">' + esc(sourceOf(x)) + "</span><br>" + esc(x.title) +
    '</td><td class="key">' + (x.waiting ? "waits" : x.ended ? (x.exit ? "code " + x.exit : "done") : x.question ? "asks" : "runs") + "</td></tr>").join("");
  if (!j) return;
  if (j.waiting) { // no report yet
    actShown = j.job; actNext = -1; actCurrent = "";
    $("log").innerHTML = '<span class="muted">Waits until the running task ends; then it runs, with its report here.</span>';
    $("dlgoutcard").hidden = true; $("dlgnotescard").hidden = true;
    return;
  }
  if (j.job !== actShown) { // another task: a clear report
    actShown = j.job; actNext = -1; actCurrent = "";
    $("log").innerHTML = ""; $("dlgoutcard").hidden = true; $("dlgnotescard").hidden = true;
  }
  await loadReport(j);
}
// loadReport shows the task's own report (when it changed), result and warnings.
async function loadReport(j) {
  let d;
  try { d = await get("/api/job/" + j.job + "/log?since=" + actNext + "&current=" + encodeURIComponent(actCurrent), "json"); } catch (e) { lost(e); return; }
  if (j.job !== actShown) return;
  if (!d.unchanged) {
    const box = $("reportbox");
    const atEnd = actNext < 0 || box.scrollTop + box.clientHeight >= box.scrollHeight - 30;
    const lines = d.lines.concat(d.current ? [d.current] : []);
    while (lines.length && !lines[0].trim()) lines.shift();
    $("log").innerHTML = lines.length ? lines.map(reportLine).join("") : '<span class="muted">Nothing reported (yet).</span>';
    actNext = d.next; actCurrent = d.current || "";
    let full; try { full = await get("/api/job/" + j.job, "json"); } catch (e) { return; }
    if (j.job === actShown) showResult(full.result || []);
    if (atEnd) box.scrollTop = box.scrollHeight;
  }
}
// reportLine is a line of a report: a step ("Opening the library:") as a heading, an issue
// (WARNING, ERROR, ISSUE, CHALLENGE, QUESTION) marked, what was done (ACTION) muted.
function reportLine(l) {
  const t = l.trim();
  if (!t) return '<div class="rblank"></div>';
  let cls = "";
  if (/^\S.*:$/.test(l)) cls = "rstep";
  else if (/^(WARNING|ERROR|Error|Warning)\b/.test(t)) cls = "rwarn";
  else if (/^(ISSUE|CHALLENGE|QUESTION):/.test(t)) cls = "rissue";
  else if (/^ACTION:/.test(t)) cls = "ract";
  return '<div class="' + cls + '">' + linkEntries(l) + "</div>";
}
// showResult shows a task's result (what became of each item, its tables) and warnings.
function showResult(results) {
  // The load's Homework is in the Statistics tab (Erik, 2026-11-28), not here.
  const outs = results.filter((r) => r.kind === "outcome").slice(-200), tabs = results.filter((r) => r.kind === "table" && r.text !== "Homework").slice(-20);
  const warns = results.filter((r) => r.kind === "warning" || r.kind === "error").slice(-200);
  $("dlgoutcard").hidden = !(outs.length || tabs.length);
  const single = !outs.length && tabs.length === 1; // one table and nothing else: the card is called after it
  $("dlgouttitle").textContent = single ? tabs[0].text : "Result";
  $("dlgout").innerHTML = (outs.length ? '<table class="list">' + outs.slice().reverse().map((o) => '<tr><td class="key">' + esc(o.key) + "</td><td>" + esc(o.action) +
      (o.text ? ' <span class="muted">(' + esc(o.text) + ")</span>" : "") + '</td><td class="key">' + (o.target ? '<a href="#" data-entry="' + esc(o.target) + '">' + esc(o.target) + "</a>" : "") + "</td></tr>").join("") + "</table>" : "") +
    tabs.map((t) => (single ? "" : '<div class="qtext">' + esc(t.text) + "</div>") + '<table class="list">' + (t.rows || []).map((r) => "<tr><td>" + esc(r.label) + '</td><td style="text-align:right">' + esc(r.value) +
      '</td><td class="muted">' + (r.action ? '<button class="plain" data-start="' + esc(r.action) + '">' + esc(r.note) + "</button>" : esc(r.note || "")) + "</td></tr>").join("") + "</table>").join("");
  $("dlgnotescard").hidden = !warns.length;
  $("dlgnotes").innerHTML = warns.slice().reverse().map((w) => { const ls = w.text.trim().split("\n"); return warnHTML((w.kind === "error" ? "Error: " : "") + ls[0], ls.slice(1)); }).join("");
}
$("actjobs").addEventListener("click", (e) => {
  const tr = e.target.closest("tr[data-job]");
  if (!tr) return;
  actSel = tr.dataset.job;
  loadActivity();
});
$("actback").onclick = () => { actSel = ""; loadActivity(); };
$("actstop").onclick = async () => { const id = $("actstop").dataset.job; try { if (id) await fetch(BASE + "/api/job/" + id + "/stop", { method: "POST" }); } catch (e) {} setTimeout(loadActivity, 300); };
$("actanswer").onclick = () => showTab("dialogue");
onShow.activity = loadActivity;
every("activity", 1000, loadActivity);
$("logend").onclick = () => { $("reportbox").scrollTop = $("reportbox").scrollHeight; };

// ---- status ----
async function loadStatus() { try { $("status").innerHTML = await get("/frag/status"); } catch (e) { lost(e); } }
onShow.status = loadStatus;
every("status", 3000, loadStatus);
$("status").addEventListener("change", async (e) => { // how AI sessions reach the library
  const way = e.target.dataset.access;
  if (!way) return;
  if (way === "sessions") { // one of the two (Erik, 2026-12-20): the chosen one on first, so the library is never out of reach
    const other = e.target.value === "lukani" ? "direct" : "lukani";
    try {
      for (const [w, s] of [[e.target.value, "on"], [other, "off"]]) {
        const r = await fetch(BASE + "/api/agentaccess/" + w + "/" + s, { method: "POST" });
        if (!r.ok) { toast(await r.text()); break; }
      }
    } catch (err) { lost(err); }
    loadStatus();
    return;
  }
  try {
    const r = await fetch(BASE + "/api/agentaccess/" + way + "/" + (e.target.type === "radio" ? e.target.value : e.target.checked ? "on" : "off"), { method: "POST" });
    if (!r.ok) toast(await r.text());
    else if (way === "mail" && views["mail-entries"]) views["mail-entries"].load();
  } catch (err) { lost(err); }
  loadStatus();
});

// ---- statistics: counted when asked ----
let statsLoaded = false;
async function loadStats() {
  $("stats").innerHTML = '<p class="muted">Counting…</p>';
  try {
    const [stats, homework] = (await get("/frag/stats")).split('<span id="hwsplit"></span>'); // the two cards
    $("stats").innerHTML = stats; $("homework").innerHTML = homework || ""; statsLoaded = true;
  } catch (e) { lost(e); }
}
onShow.stats = () => { if (!statsLoaded) loadStats(); };

// ---- plugins: per plugin, the entries per value of its fields with choices (web_plugins.go) ----
onShow.plugins = async () => {
  try { $("pluginlists").innerHTML = await get("/frag/plugins"); } catch (e) { lost(e); return; }
  for (const a of $("pluginlists").querySelectorAll("[data-entry]")) a.onclick = (e) => { e.preventDefault(); openEntry(a.dataset.entry); };
};
$("statsrefresh").onclick = loadStats;

// ---- search: a BibDesk-like table, filtered, sorted and paged by the service ----
// The Search tab and each Select tab are a SearchView; the column layout is shared.
const VENUE = "booktitle/journal"; // one column for the two: an entry has at most one of them (web_index.go)
const defaultLayout = { cols: ["year", "author", "title", VENUE, "entrytype"], widths: {}, sort: "", desc: false };
const defaultWidth = { year: 60, author: 260, title: 420, booktitle: 240, journal: 220, [VENUE]: 300, citekey: 220, entrytype: 110, groups: 200 };
let layout = JSON.parse(JSON.stringify(defaultLayout)), layoutVersion = 0;
let fields = [];
const PAGE = 200;
const COPYICON = '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>';
const PDFICON = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6"/></svg>';
function width(c) { return layout.widths[c] || defaultWidth[c] || 160; }
// joinVenue makes one column of booktitle and journal in a layout from before there was one
// (v30.390), once: who then wants the two apart chooses them under Columns…
function joinVenue() {
  if (load("venuejoined", false)) return;
  save("venuejoined", true);
  if (!layout.cols.includes("booktitle") || !layout.cols.includes("journal") || layout.cols.includes(VENUE)) return;
  const at = layout.cols.findIndex((c) => c === "booktitle" || c === "journal");
  layout.cols[at] = VENUE;
  layout.cols = layout.cols.filter((c) => c !== "booktitle" && c !== "journal");
  if (layout.sort === "booktitle" || layout.sort === "journal") layout.sort = VENUE;
  saveLayout();
}
function saveLayout() { layoutVersion++; save("layout", layout); }
function esc(s) { return String(s).replace(/[&<>"]/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[ch]); }
const views = {}; // by tab name

class SearchView {
  constructor(panel, sel, grp) { // sel: a Select tab's info, or null; grp: a group's tab (its name), or null
    this.panel = panel; this.sel = sel; this.grp = grp || null; this.lastTick = -1;
    panel.appendChild($("searchtpl").content.cloneNode(true));
    const q = (c) => panel.querySelector("." + c);
    this.el = { q: q("q"), count: q("count"), groupadd: q("groupadd"), groupchips: q("groupchips"), gridbox: q("gridbox"),
                grid: q("grid"), gridmore: q("gridmore"), selbar: q("selbar"), selonly: q("selonly"),
                selinfo: q("selinfo"), selmsg: q("selmsg"), selname: q("selname"), inabs: q("inabs"), defmerge: q("defmerge"), defmail: q("defmail"), defgroup: q("defgroup") };
    this.rows = []; this.total = 0; this.gen = 0; this.busy = false; this.query = ""; this.groups = new Set();
    this.only = false; this.started = false; this.seenLayout = -1;
    // The fixed columns, before those of the layout: in a Select tab the selection (tick and
    // copy), and the PDF.
    // With "Define merge" ticked, last (just before the layout's columns, the year first), a
    // tick per entry for the merge tray (Erik, 2026-12-01; on request since 2026-12-16).
    this.setFixed();
    const el = this.el;
    for (const [box, pref] of [[el.defmerge, "definemerge"], [el.defmail, "preparemail"], [el.defgroup, "movetogroup"]]) box.addEventListener("change", () => { // for all the search tabs, and kept
      save(pref, box.checked);
      for (const v of Object.values(views)) if (v instanceof SearchView) { v.setFixed(); if (v.started) { v.header(); v.renderRows(0); } }
    });
    el.gridbox.addEventListener("scroll", () => {
      if (this.rows.length < this.total && el.gridbox.scrollTop + el.gridbox.clientHeight > el.gridbox.scrollHeight - 600) this.fetchRows(false);
    });
    let typing;
    el.q.addEventListener("input", () => { clearTimeout(typing); typing = setTimeout(() => { this.query = el.q.value.trim(); this.reload(); }, 300); });
    el.q.addEventListener("keydown", (e) => { if (e.key === "Enter") { clearTimeout(typing); this.query = el.q.value.trim(); this.reload(); } });
    el.inabs.addEventListener("change", () => { if (this.query) this.reload(); });
    // A click anywhere on a row opens the entry, but on its buttons and tick (they act
    // themselves) and when it ends selecting text.
    // A PDF dropped on a row becomes that entry's PDF.
    let over = null;
    el.grid.addEventListener("dragover", (e) => {
      const tr = e.target.closest("tbody tr[data-key]");
      if (!tr || !draggingFiles(e)) return;
      e.preventDefault(); e.dataTransfer.dropEffect = "copy";
      if (over !== tr) { if (over) over.classList.remove("dropping"); over = tr; tr.classList.add("dropping"); }
    });
    el.grid.addEventListener("dragleave", (e) => { if (over && !over.contains(e.relatedTarget)) { over.classList.remove("dropping"); over = null; } });
    el.grid.addEventListener("drop", async (e) => {
      const tr = e.target.closest("tbody tr[data-key]");
      if (over) { over.classList.remove("dropping"); over = null; }
      if (!tr || !draggingFiles(e)) return;
      e.preventDefault();
      if (await uploadPDF(tr.dataset.key, e.dataTransfer.files[0])) {
        const row = this.rows.find((r) => r.k === tr.dataset.key);
        if (row) { row.pdf = true; const top = el.gridbox.scrollTop; this.renderRows(0); el.gridbox.scrollTop = top; }
      }
    });
    el.grid.addEventListener("click", (e) => {
      const tr = e.target.closest("tbody tr[data-key]");
      if (!tr || e.target.closest(".tick, .mergetick, .mailtick, .grouptick, button, a") || String(window.getSelection())) return;
      openEntry(tr.dataset.key);
    });
    el.grid.addEventListener("change", (e) => {
      const box = e.target.closest(".mergetick");
      if (box) markForMerge("entries", box.closest("tr[data-key]").dataset.key);
      const group = e.target.closest(".groupallticks");
      if (group) this.tickAllForGroup(group.checked);
      const mail = e.target.closest(".mailtick");
      if (mail) markForMail(mail.closest("tr[data-key]").dataset.key);
    });
    el.grid.addEventListener("click", (e) => { // a click, not a change: with shift, the range from the last one
      const box = e.target.closest(".grouptick"); if (!box) return;
      const n = +box.closest("tr[data-n]").dataset.n, last = this.lastGroupTick, range = e.shiftKey && last >= 0 && last < this.rows.length;
      this.lastGroupTick = n;
      tickForGroup(this.rows.slice(range ? Math.min(n, last) : n, (range ? Math.max(n, last) : n) + 1).map((r) => r.k), box.checked);
    });
    el.groupadd.onchange = () => { const g = el.groupadd.value; if (g) { this.groups.add(g); this.reload(); } };
    q("resetcols").onclick = () => { layout = JSON.parse(JSON.stringify(defaultLayout)); saveLayout(); this.reload(); };
    q("choosecols").onclick = () => this.chooseColumns();
    if (sel) {
      el.selbar.hidden = false; el.selonly.hidden = false;
      // The Selection filter; amber once a tick changed while it is on (the list shows the
      // selection as it was): a click then brings the list to the selection as it is now.
      el.selonly.onclick = () => {
        if (this.only && this.onlyStale) this.markOnlyStale(false);
        else { this.only = !this.only; el.selonly.classList.toggle("on", this.only); this.keepState(); this.markOnlyStale(false); }
        this.reload();
      };
      el.grid.addEventListener("click", (e) => { const t = e.target.closest(".tick"); if (t) { e.stopPropagation(); this.toggle(t); } });
      q("selsave").onclick = () => this.selAction("save");
      q("selsync").onclick = () => this.selAction("sync");
      q("selgit").onclick = () => this.selAction("gitpush");
      q("selmatch").onclick = () => this.matchDblp();
      q("seldup").onclick = () => this.fixDuplicates();
      q("selclose").onclick = () => this.closeSelect();
      this.setInfo(sel);
      this.checkCandidates();
    }
    if (grp) { // a group's tab: the member ticks; "Members" shows only the members
      el.selbar.hidden = false; el.selonly.hidden = false;
      el.selonly.textContent = "Members"; el.selonly.title = "Show only the members of " + grp;
      for (const c of ["selsave", "selsync", "selgit"]) q(c).hidden = true;
      el.selname.textContent = (isPluginCollection(grp) ? "Collection: " + collectionValue(grp) : "Group: " + grp);
      this.only = true; el.selonly.classList.add("on"); // opens on its members; off: the whole library, to add to it
      el.selonly.onclick = () => { this.only = !this.only; el.selonly.classList.toggle("on", this.only); this.reload(); };
      el.grid.addEventListener("click", (e) => { const t = e.target.closest(".mtick"); if (t) { e.stopPropagation(); this.memberClick(t, e.shiftKey); } });
      q("selclose").onclick = () => this.closeSelect();
      if (!isPluginCollection(grp)) { // a plugin's collection is its field's value: not deleted here
        const del = document.createElement("button"); del.className = "plain"; del.textContent = "Delete group";
        del.title = "Delete this group: its entries are taken out of it (they stay in the library), and the rules no longer mention it";
        q("selclose").before(del);
        del.onclick = () => this.deleteGroup();
      } else this.collectionState();
      this.memberInfo();
    }
    this.restoreState();
  }
  // The search, groups and sorting of this tab, kept across a restart (web_restore.go).
  stateName() { return this.sel ? "sel-" + this.sel.id : this.grp ? "grp-" + this.grp : "search"; }
  keepState() {
    const all = Object.assign({}, load("tabviews", {}));
    all[this.stateName()] = { q: this.query, groups: [...this.groups], selSort: !!this.selSort, selDesc: !!this.selDesc, only: this.only };
    save("tabviews", all);
  }
  restoreState() {
    const st = load("tabviews", {})[this.stateName()];
    if (!st) return;
    this.query = st.q || ""; this.el.q.value = this.query;
    this.groups = new Set(st.groups || []);
    this.selSort = !!st.selSort; this.selDesc = !!st.selDesc;
    if ((this.sel || this.grp) && typeof st.only === "boolean") { this.only = st.only; this.el.selonly.classList.toggle("on", this.only); }
  }
  show() {
    if (!this.started || this.seenLayout !== layoutVersion) { this.started = true; this.reload(); }
    if (this.sel) this.checkCandidates(); // a match may have run meanwhile
    this.el.q.focus();
  }
  // checkCandidates shows "Match DBLP candidates" only when selected entries have DBLP
  // candidates, and "Fix duplicates" only when they have possible duplicates (soon after
  // a tick: the ticks may come in a row). Each is checked on its own: one not known yet
  // (a job runs, the library reloads after one) keeps its button as it is and is asked
  // again soon, without hiding the other.
  checkCandidates(later) {
    clearTimeout(this.candTimer);
    this.candTimer = setTimeout(async () => {
      let again = false;
      const b = this.panel.querySelector(".selmatch");
      try {
        const d = await this.post("candidates"), n = d.candidates || 0;
        if (n < 0) again = true;
        else {
          b.hidden = n === 0;
          b.textContent = "Match DBLP candidates (" + n + ")";
          b.title = n + " selected entr" + (n === 1 ? "y has" : "ies have") + " DBLP candidates (same title) without a DBLP key: offer them (questions in the Dialogue tab)";
        }
      } catch (e) { again = true; }
      // Possible duplicates of the selected entries (Erik, 2026-12-03): after the DBLP
      // button, as a DBLP match often brings duplicates in.
      const dup = this.panel.querySelector(".seldup");
      try {
        const d = await this.post("duplicates"), n = d.duplicates || 0;
        if (n < 0) again = true;
        else {
          dup.hidden = n === 0;
          dup.textContent = "Fix duplicates (" + n + ")";
          dup.title = n + " selected entr" + (n === 1 ? "y has" : "ies have") + " possible duplicates (same title, not yet told apart): resolve them (questions in the Dialogue tab)";
        }
      } catch (e) { again = true; }
      if (again && this.panel.isConnected) this.checkCandidates(true);
    }, later ? 5000 : 0);
  }
  async fixDuplicates() {
    try { await this.post("fixdup"); this.panel.querySelector(".seldup").hidden = true; showTab("dialogue"); loadActions(); }
    catch (e) { lost(e); alert(e.message || e); }
  }
  async matchDblp() {
    try { await this.post("match"); this.panel.querySelector(".selmatch").hidden = true; showTab("dialogue"); loadActions(); }
    catch (e) { lost(e); alert(e.message || e); }
  }
  header() {
    this.seenLayout = layoutVersion;
    const g = this.el.grid, cg = g.querySelector("colgroup"), tr = g.querySelector("thead tr");
    cg.innerHTML = this.fixed.map((f) => '<col style="width:' + f[1] + 'px">').join("") + layout.cols.map((c) => '<col style="width:' + width(c) + 'px">').join("");
    tr.innerHTML = "";
    for (const [name] of this.fixed) {
      const th = document.createElement("th");
      th.className = "op";
      if (name === "copy") { // not sorted on: a button per entry
        th.title = this.sel ? "Copy a selected entry's local key (as in the .keys file) to the clipboard" : "Copy an entry's key (its preferred alias) to the clipboard";
        th.innerHTML = '<span style="opacity:.4">' + COPYICON + "</span>";
        tr.appendChild(th);
        continue;
      }
      if (name === "merge") { // not sorted on: the tray is the browser's
        th.title = "Tick the entries to merge (the tray at the bottom); with two or more, Merge in the tray or an entry's pop-up";
        th.textContent = "merge";
        tr.appendChild(th);
        continue;
      }
      if (name === "mail") {
        th.title = "Tick the entries for an e-mail (the tray at the bottom); then Compose";
        th.textContent = "e-mail";
        tr.appendChild(th);
        continue;
      }
      if (name === "togroup") {
        th.title = "Tick the entries for a group (shift-click: the range from the last one clicked); this one: all entries that match. Then Move/add in the tray at the bottom";
        th.innerHTML = '<label style="cursor:pointer"><input type="checkbox" class="groupallticks" style="margin:0;vertical-align:middle"> group</label>';
        tr.appendChild(th);
        continue;
      }
      th.title = name === "sel" ? "Selected: sort on it" : name === "member" ? "Member of " + this.grp + ": sort on it (members first)" : "PDF: sort on having one";
      th.innerHTML = (name === "sel" || name === "member" ? '<span class="headtick">✓</span>' : PDFICON) +
        (this.sortKey() === name ? ((this.selSort ? this.selDesc : layout.desc) ? " ▼" : " ▲") : "");
      th.onclick = () => this.sortOn(name);
      tr.appendChild(th);
    }
    layout.cols.forEach((c, i) => {
      const th = document.createElement("th");
      th.textContent = c + (this.sortKey() === c ? (layout.desc ? " ▼" : " ▲") : "");
      th.title = c;
      th.draggable = true;
      const grip = document.createElement("span");
      grip.className = "grip";
      grip.onmousedown = (ev) => this.resizeStart(ev, c, i);
      grip.onclick = (ev) => ev.stopPropagation();
      grip.draggable = false;
      th.appendChild(grip);
      th.onclick = () => this.sortOn(c);
      th.ondragstart = (ev) => { ev.dataTransfer.setData("text/plain", String(i)); ev.dataTransfer.effectAllowed = "move"; };
      th.ondragover = (ev) => { ev.preventDefault(); th.classList.add("drop"); };
      th.ondragleave = () => th.classList.remove("drop");
      th.ondrop = (ev) => { ev.preventDefault(); th.classList.remove("drop"); this.moveCol(+ev.dataTransfer.getData("text/plain"), i); };
      tr.appendChild(th);
    });
    this.fitWidth();
  }
  // setFixed sets the fixed columns, with the merge ticks when "Define merge" is ticked,
  // the e-mail ticks when "Prepare e-mail" is, and the group ticks when "Move/add to group" is.
  setFixed() {
    this.merging = !!load("definemerge", false);
    this.el.defmerge.checked = this.merging;
    this.mailing = !!load("preparemail", false);
    this.el.defmail.checked = this.mailing;
    this.grouping = !!load("movetogroup", false);
    this.el.defgroup.checked = this.grouping; this.lastGroupTick = -1;
    this.fixed = [["copy", 26], ...(this.sel ? [["sel", 40]] : this.grp ? [["member", 56]] : []), ["pdf", 42], ...(this.merging ? [["merge", 50]] : []), ...(this.mailing ? [["mail", 50]] : []), ...(this.grouping ? [["togroup", 70]] : [])];
    this.opW = this.fixed.reduce((w, f) => w + f[1], 0);
  }
  fitWidth() { this.el.grid.style.width = this.opW + layout.cols.reduce((s, c) => s + width(c), 0) + "px"; }
  resizeStart(ev, c, i) {
    ev.preventDefault(); ev.stopPropagation();
    const col = this.el.grid.querySelectorAll("col")[i + this.fixed.length], x0 = ev.clientX, w0 = width(c);
    const move = (e) => { layout.widths[c] = Math.max(40, w0 + e.clientX - x0); col.style.width = layout.widths[c] + "px"; this.fitWidth(); };
    const up = () => { document.removeEventListener("mousemove", move); document.removeEventListener("mouseup", up); saveLayout(); this.seenLayout = layoutVersion; };
    document.addEventListener("mousemove", move);
    document.addEventListener("mouseup", up);
  }
  moveCol(from, to) {
    if (from === to || isNaN(from)) return;
    const c = layout.cols.splice(from, 1)[0];
    layout.cols.splice(to, 0, c);
    saveLayout();
    this.header();
    this.renderRows(0);
  }
  sortKey() { return this.selSort ? (this.grp ? "member" : "sel") : layout.sort; }
  sortOn(c) {
    if (c === "sel" || c === "member") { // a Select or group tab's own sorting, not in the shared layout
      if (this.selSort) this.selDesc = !this.selDesc; else { this.selSort = true; this.selDesc = false; }
      this.keepState(); this.header(); this.fetchRows(true); return;
    }
    this.selSort = false;
    if (layout.sort === c) layout.desc = !layout.desc;
    else { layout.sort = c; layout.desc = c === "year"; }
    saveLayout();
    this.reload();
  }
  chooseColumns() {
    const html = '<div class="columns">' + fields.map((f) => '<label><input type="checkbox" value="' + esc(f) + '"' +
      (layout.cols.includes(f) ? " checked" : "") + "> " + esc(f) + "</label>").join("") + "</div>";
    popup("Columns", html, false);
    for (const box of $("mbody").querySelectorAll("input")) box.onchange = () => {
      if (box.checked) layout.cols.push(box.value); else layout.cols = layout.cols.filter((c) => c !== box.value);
      if (layout.sort !== "pdf" && !layout.cols.includes(layout.sort)) layout.sort = "";
      saveLayout(); this.reload();
    };
  }
  // tickAllForGroup ticks every entry that matches (also those not scrolled to yet), or takes
  // them out again.
  async tickAllForGroup(on) {
    let keys = this.rows.map((r) => r.k);
    if (this.total > 5000) { toast("Too many at once: " + this.total.toLocaleString() + " entries. Limit the list to 5,000 first."); showTray(); return; }
    if (this.rows.length < this.total) {
      const p = new URLSearchParams({ q: this.query, groups: [...this.groups].join("\n"), cols: "", from: 0, n: 5000 });
      if (this.sel) { p.set("sel", this.sel.id); if (this.only) p.set("only", "1"); }
      if (this.grp) { p.set("member", this.grp); if (this.only) p.set("only", "1"); }
      if (this.el.inabs.checked) p.set("abs", "1");
      try { keys = (await get("/api/entries?" + p, "json")).rows.map((r) => r.k); } catch (e) { lost(e); showTray(); return; }
    }
    tickForGroup(keys, on);
  }
  showGroups(groups) { // the group filter: a drop-down adds one, a dark-blue chip (×) removes it
    const add = this.el.groupadd, chips = this.el.groupchips;
    const open = (groups || []).filter((g) => !this.groups.has(g.name));
    add.innerHTML = '<option value="">' + (this.groups.size ? "+ group" : "Group filter…") + "</option>" +
      open.map((g) => '<option value="' + esc(g.name) + '">' + esc(g.name) + " (" + g.n + ")</option>").join("");
    add.hidden = open.length === 0;
    chips.innerHTML = "";
    for (const g of groups || []) {
      if (!this.groups.has(g.name)) continue;
      const c = document.createElement("span");
      c.className = "groupchip";
      c.innerHTML = esc(g.name) + ' <span class="n">' + g.n + '</span><button title="Remove this group filter">×</button>';
      c.querySelector("button").onclick = () => { this.groups.delete(g.name); this.reload(); };
      chips.appendChild(c);
    }
  }
  // copyHTML: for a selected entry, a button putting its local key (as in the .keys file) on
  // the clipboard, for citing it in LaTeX.
  copyHTML(r) {
    if (r.t !== 1 || !r.l) return '<span class="copyslot"></span>';
    return '<button class="copykey" data-copy="' + esc(r.l) + '" title="Copy ' + esc(r.l) + ' to the clipboard">' + COPYICON + "</button>";
  }
  // ---- a group's tab: the member ticks ----
  memberHTML(on) {
    if (this.fixedMembers) return '<span class="tick mtick' + (on ? " on" : "") + '" style="cursor:default;opacity:.6" title="' + (on ? "Member" : "Not a member") + ': set in ' + esc(this.fixedMembers) + ', not here">✓</span>';
    return '<span class="tick mtick' + (on ? " on" : "") + '" title="' + (on ? "Member; click to take it out" : "Not a member; click to add it") + ' (shift-click: the range from the last one clicked)">✓</span>';
  }
  // collectionState: a plugin's collection (pluginCollections): its plugin and label in the
  // bar; fixed, its member ticks only show (Erik, 2026-12-24: "a warning that we cannot
  // remove/add entries").
  collectionState() {
    const c = pluginCollections[this.grp];
    if (!c) return;
    this.el.selname.textContent = c.plugin + ": " + collectionValue(this.grp);
    const was = this.fixedMembers;
    this.fixedMembers = c.fixed ? c.plugin : "";
    if (c.fixed) this.el.selmsg.textContent = "Members are set in " + c.plugin + " (harvested): not added or taken out here.";
    if (was !== this.fixedMembers && this.started) this.renderRows(0);
  }
  // memberClick adds the row to the group or takes it out; with shift, the rows from the
  // last one clicked to this one all get this row's new state.
  async memberClick(tick, shift) {
    if (this.fixedMembers) { this.el.selmsg.textContent = "Members are set in " + this.fixedMembers + " (harvested): not added or taken out here."; return; }
    const n = +tick.closest("tr[data-n]").dataset.n, want = !this.rows[n].m;
    let from = n, to = n;
    if (shift && this.lastTick >= 0 && this.lastTick < this.rows.length) { from = Math.min(n, this.lastTick); to = Math.max(n, this.lastTick); }
    this.lastTick = n;
    const keys = [];
    for (let i = from; i <= to; i++) if (this.rows[i].m !== want) keys.push(i);
    if (!keys.length) return;
    if (keys.length > 1 && !confirm((want ? "Add " : "Take ") + keys.length + " entries " + (want ? "to " : "out of ") + this.grp + "?")) return;
    const body = { [want ? "add" : "remove"]: keys.map((i) => this.rows[i].k) };
    for (const i of keys) this.rows[i].m = want; // shown at once; set back when the save fails
    this.paintMembers(keys);
    const say = (m) => { this.el.selmsg.textContent = m; };
    say("Saving…");
    try {
      const r = await fetch(BASE + "/api/group/" + encodeURIComponent(this.grp), { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
      if (!r.ok) throw new Error(await r.text());
      const d = await awaitSave(await r.json(), say);
      if (!d.ok) throw new Error(d.message || "not saved");
      say(d.message || "");
    } catch (e) {
      lost(e); for (const i of keys) this.rows[i].m = !want; this.paintMembers(keys); say(String(e.message || e));
    }
    this.memberInfo();
    groupsChanged();
  }
  async deleteGroup() {
    const g = this.grp, say = (m) => { this.el.selmsg.textContent = m; };
    let p;
    try { p = await get("/api/groupdelete?group=" + encodeURIComponent(g), "json"); } catch (e) { lost(e); return; }
    if (p.error) { say(p.error); return; }
    const rules = p.changes.length ? "\n\nThe rules change (the old ones are kept):\n" + p.changes.join("\n") : "\n\nThe rules do not mention it.";
    if (!confirm("Delete the group " + g + "?\n\n" + p.members + " entr" + (p.members === 1 ? "y is" : "ies are") +
      " taken out of it; they stay in the library." + rules)) return;
    say("Deleting…");
    try {
      const r = await fetch(BASE + "/api/groupdelete?group=" + encodeURIComponent(g), { method: "POST" });
      if (!r.ok) throw new Error(await r.text());
      const d = await awaitSave(await r.json(), say);
      if (!d.ok) throw new Error(d.message || "not deleted");
      toast(d.message || "Group " + g + " deleted.");
      save("grouptabs", shownGroups().filter((n) => n !== g)); dropGroupTab(g); groupsChanged();
    } catch (e) { lost(e); say(String(e.message || e)); }
  }
  paintMembers(list) {
    for (const i of list) { const t = this.el.grid.querySelector('tr[data-n="' + i + '"] .mtick'); if (t) t.outerHTML = this.memberHTML(this.rows[i].m); }
  }
  async memberInfo() {
    if (isPluginCollection(this.grp)) {
      try { const f = (await get("/api/plugingroups", "json") || []).find((x) => this.grp.startsWith(x.field + "="));
            const v = f && f.values.find((x) => f.field + "=" + x.name === this.grp); this.el.selinfo.textContent = (v ? v.n : 0) + " members"; } catch (e) { /* shown next time */ }
      return;
    }
    try { const g = (await get("/api/groups", "json") || []).find((x) => x.name === this.grp); this.el.selinfo.textContent = (g ? g.n : 0) + " members"; } catch (e) { /* shown next time */ }
  }
  tickHTML(state) {
    const cls = state === 1 ? "tick on" : state === 2 ? "tick kept" : "tick";
    const title = state === 1 ? "Selected; click to unselect" : state === 2 ? "Unselected, its local key kept until saved; click to select it again" : "Click to select";
    return '<span class="' + cls + '" title="' + title + '">✓</span>';
  }
  renderRows(from) { // rows from 'from' on (0: all again)
    const body = this.el.grid.querySelector("tbody");
    if (from === 0) body.innerHTML = "";
    const html = [];
    for (let n = from; n < this.rows.length; n++) {
      const r = this.rows[n];
      html.push('<tr data-key="' + esc(r.k) + '" data-n="' + n + '">' + '<td class="op">' + (this.sel ? this.copyHTML(r) : r.a ? '<button class="copykey" data-copy="' + esc(r.a) + '" title="Copy ' + esc(r.a) + ' (its preferred alias) to the clipboard">' + COPYICON + "</button>" : "") + "</td>" +
        (this.sel ? '<td class="op">' + this.tickHTML(r.t) + "</td>" : "") +
        (this.grp ? '<td class="op">' + this.memberHTML(r.m) + "</td>" : "") + '<td class="op">' +
        (r.pdf ? '<button class="rowpdf" data-pdf="' + esc(r.k) + '" title="Open the PDF">' + PDFICON + "</button><span></span>"
               : r.get ? '<button class="rowpdf faded" data-getpdf="' + esc(r.k) + '" title="No PDF yet: download it (from its url or eprint)">' + PDFICON + "</button><span></span>"
               : r.link ? fieldIconHTML(r.link) : "") + "</td>" +
        (!this.merging ? "" : '<td class="op"><input type="checkbox" class="mergetick" title="To merge"' + (mergeTray.entries.includes(r.k) ? " checked" : "") + "></td>") +
        (!this.mailing ? "" : '<td class="op"><input type="checkbox" class="mailtick" title="For the e-mail"' + (mailTray.includes(r.k) ? " checked" : "") + "></td>") +
        (!this.grouping ? "" : '<td class="op"><input type="checkbox" class="grouptick" title="For a group"' + (groupTray.has(r.k) ? " checked" : "") + "></td>"));
      for (const c of layout.cols) {
        const v = r.cells[c] || "";
        html.push("<td" + (r.inh[c] ? ' class="inh"' : "") + ' title="' + esc(v) + '">' + esc(v) + "</td>");
      }
      html.push("</tr>");
    }
    body.insertAdjacentHTML("beforeend", html.join(""));
    const filtered = this.query || this.groups.size || this.only;
    this.el.count.textContent = this.total.toLocaleString() + (this.total === 1 ? " entry" : " entries") + (filtered ? " match" + (this.total === 1 ? "es" : "") : "");
    this.el.gridmore.textContent = this.rows.length < this.total ? "Scroll for more (" + this.rows.length.toLocaleString() + " shown)…" : "";
  }
  async fetchRows(reset) {
    if (this.busy && !reset) return;
    const my = reset ? ++this.gen : this.gen;
    this.busy = true;
    const from = reset ? 0 : this.rows.length;
    if (reset) this.el.gridmore.textContent = "Loading…";
    const p = new URLSearchParams({ q: this.query, groups: [...this.groups].join("\n"), sort: this.sortKey(),
                                    desc: (this.selSort ? this.selDesc : layout.desc) ? "1" : "0",
                                    cols: layout.cols.join(","), from, n: PAGE });
    if (this.sel) { p.set("sel", this.sel.id); if (this.only) p.set("only", "1"); }
    if (this.grp) { p.set("member", this.grp); if (this.only) p.set("only", "1"); }
    if (this.el.inabs.checked) p.set("abs", "1");
    if (!fields.length) p.set("fields", "1");
    try {
      const d = await get("/api/entries?" + p, "json");
      if (my !== this.gen) return;
      if (d.fields) fields = d.fields;
      if (reset && d.groups) this.showGroups(d.groups);
      this.total = d.total;
      const got = (d.rows || []).map((r) => {
        const cells = {}, inh = {};
        layout.cols.forEach((c, i) => { cells[c] = r.c[i]; });
        for (const i of r.i || []) inh[layout.cols[i]] = true;
        return { k: r.k, cells, inh, pdf: !!r.p, get: !!r.g, link: r.lk || null, t: r.t || 0, l: r.l || "", m: !!r.m, a: r.a || "" };
      });
      if (reset) this.rows = got; else this.rows.push(...got);
      this.renderRows(reset ? 0 : this.rows.length - got.length);
    } catch (e) { lost(e); if (my === this.gen) this.el.gridmore.textContent = String(e.message || e); }
    finally { if (my === this.gen) this.busy = false; }
  }
  reload() { this.lastGroupTick = -1; this.keepState(); this.header(); this.el.gridbox.scrollTop = 0; this.fetchRows(true); }
  // refreshRows fetches the rows shown again (a new index), keeping the scroll position.
  async refreshRows() {
    if (this.only && this.onlyStale) return; // the Selection button (amber) brings it up to date
    const top = this.el.gridbox.scrollTop, n = Math.max(this.rows.length, PAGE);
    const my = ++this.gen;
    const p = new URLSearchParams({ q: this.query, groups: [...this.groups].join("\n"), sort: this.sortKey(),
      desc: (this.selSort ? this.selDesc : layout.desc) ? "1" : "0", cols: layout.cols.join(","), from: 0, n: Math.min(n, 5000) });
    if (this.sel) { p.set("sel", this.sel.id); if (this.only) p.set("only", "1"); }
    if (this.grp) { p.set("member", this.grp); if (this.only) p.set("only", "1"); }
    try {
      const d = await get("/api/entries?" + p, "json");
      if (my !== this.gen) return;
      this.total = d.total;
      if (d.groups) this.showGroups(d.groups);
      this.rows = (d.rows || []).map((r) => {
        const cells = {}, inh = {};
        layout.cols.forEach((c, i) => { cells[c] = r.c[i]; });
        for (const i of r.i || []) inh[layout.cols[i]] = true;
        return { k: r.k, cells, inh, pdf: !!r.p, get: !!r.g, link: r.lk || null, t: r.t || 0, l: r.l || "", m: !!r.m, a: r.a || "" };
      });
      this.renderRows(0);
      this.el.gridbox.scrollTop = top;
    } catch (e) { lost(e); }
  }

  // ---- Select tabs ----
  setInfo(info) {
    const taken = this.sel && this.sel.external !== undefined && info.external !== this.sel.external;
    this.sel = Object.assign(this.sel || {}, info);
    if (taken) this.reload(); // the .keys file changed outside this tab: its ticks taken in
    const el = this.el;
    el.selname.textContent = info.name + ".keys";
    el.selname.title = info.dir;
    el.selinfo.textContent = info.selected + " selected" + (info.kept ? ", " + info.kept + " kept (blue)" : "") +
      (info.unknown ? ", " + info.unknown + " not in the library (kept)" : "") +
      (info.changes ? " — " + info.changes + " change" + (info.changes === 1 ? "" : "s") + " not saved" : "");
    el.selmsg.textContent = [info.message, info.outside].filter(Boolean).join(" ");
    const gb = this.panel.querySelector(".selgit"); if (gb) gb.hidden = !info.git;
  }
  async post(action, body) {
    const r = await fetch(BASE + "/api/select/" + this.sel.id + "/" + action, { method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams(body || {}) });
    if (!r.ok) throw new Error(await r.text());
    return r.status === 204 ? null : r.json();
  }
  markOnlyStale(stale) {
    this.onlyStale = stale;
    this.el.selonly.classList.toggle("stale", stale);
    this.el.selonly.title = stale ? "The list shows the selection as it was; click to show it as it is now"
                                  : "Show only the selected entries (green and amber)";
  }
  setTick(key, state) { // a tick changed elsewhere (an entry's pop-up)
    if (this.only) this.markOnlyStale(true);
    const row = this.rows.find((r) => r.k === key);
    if (row) row.t = state;
    const tr = this.el.grid.querySelector('tr[data-key="' + CSS.escape(key) + '"] .tick');
    if (tr) tr.outerHTML = this.tickHTML(state);
    this.refreshRows(); // its local key (the copy button) comes with the rows
  }
  async toggle(tick) {
    const tr = tick.closest("tr[data-key]");
    try {
      const d = await this.post("toggle", { key: tr.dataset.key });
      const row = this.rows.find((r) => r.k === tr.dataset.key);
      if (row) { row.t = d.state; row.l = d.local || ""; }
      const slot = tr.querySelector(".copykey, .copyslot");
      tick.outerHTML = this.tickHTML(d.state);
      if (slot && row) slot.outerHTML = this.copyHTML(row);
      if (this.only) this.markOnlyStale(true);
      this.setInfo(d.info);
      this.checkCandidates(true);
      if (d.error) alert(d.error);
    } catch (e) { lost(e); alert(e.message || e); }
  }
  async selAction(action) {
    try { const d = await this.post(action); this.setInfo(d.info); if (action === "save" || action === "sync" || action === "gitpush") { this.reload(); this.checkCandidates(true); } }
    catch (e) { lost(e); alert(e.message || e); }
  }
  async closeSelect() {
    if (this.grp) { save("grouptabs", shownGroups().filter((n) => n !== this.grp)); dropGroupTab(this.grp); renderGroupsTab(); return; }
    if (this.sel.changes > 0) {
      popup("Close " + this.sel.name, '<p>' + this.sel.changes + " change" + (this.sel.changes === 1 ? "" : "s") + " to " + esc(this.sel.name) +
        ".keys not saved.</p><p><button class=\"action\" id=\"cs-save\">Save and close</button> <button class=\"action danger\" id=\"cs-discard\">Close without saving</button> <button class=\"plain\" id=\"cs-cancel\">Cancel</button></p>", false);
      $("cs-cancel").onclick = closePopup;
      $("cs-save").onclick = async () => { closePopup(); try { await this.post("save"); await this.post("close"); dropSelectTab(this.sel.id); } catch (e) { alert(e.message || e); } };
      $("cs-discard").onclick = async () => { closePopup(); try { await this.post("close", { discard: "1" }); dropSelectTab(this.sel.id); } catch (e) { alert(e.message || e); } };
      return;
    }
    try { await this.post("close"); } catch (e) { /* already closed */ }
    dropSelectTab(this.sel.id);
  }
}

// ---- Select tabs: opened by -select on the command line; found by asking the service ----
function dropSelectTab(id) {
  const name = "sel-" + id;
  const b = document.querySelector('.tabs button[data-tab="' + name + '"]');
  if (b) b.remove();
  if ($("panel-" + name)) $("panel-" + name).remove();
  delete views[name];
  if (current === name) showTab("search");
}
// selectLabels names the Select tabs: the file name, with as many of its folders
// in front as it takes to tell tabs of files with the same name apart.
function selectLabels(list) {
  const parts = list.map((info) => info.dir.split("/").filter(Boolean));
  const depth = list.map(() => 0);
  const label = (i) => (depth[i] ? parts[i].slice(-depth[i]).join("/") + "/" : "") + list[i].name;
  for (let changed = true; changed; ) {
    changed = false;
    const seen = {};
    list.forEach((_, i) => { (seen[label(i)] = seen[label(i)] || []).push(i); });
    for (const same of Object.values(seen)) {
      if (same.length < 2) continue;
      for (const i of same) if (depth[i] < parts[i].length) { depth[i]++; changed = true; }
    }
  }
  return list.map((_, i) => label(i));
}
async function refreshSelects() {
  let list;
  try { list = await get("/api/selects", "json"); } catch (e) { lost(e); return; }
  list = list || [];
  const labels = selectLabels(list);
  const open = new Set();
  for (const [i, info] of list.entries()) {
    const name = "sel-" + info.id;
    open.add(name);
    const tabHTML = "Select: " + esc(labels[i]) + '<span class="tabx" title="Close this tab">×</span>';
    if (views[name]) {
      views[name].setInfo(info);
      const b = document.querySelector('.tabs button[data-tab="' + name + '"]');
      if (b && b.dataset.label !== labels[i]) { b.innerHTML = tabHTML; b.dataset.label = labels[i]; }
      continue;
    }
    const b = document.createElement("button");
    b.dataset.tab = name;
    b.dataset.label = labels[i];
    b.className = "seltab";
    b.title = info.dir + "/" + info.name + ".keys";
    b.innerHTML = tabHTML;
    $("tabs").appendChild(b); arrangeTabs(); // after Search (arrangeTabs)
    const panel = document.createElement("section");
    panel.className = "panel fill";
    panel.id = "panel-" + name;
    panel.hidden = true;
    document.querySelector("main").appendChild(panel);
    views[name] = new SearchView(panel, info);
    onShow[name] = () => views[name].show();
  }
  for (const name of Object.keys(views)) if (name.startsWith("sel-") && !open.has(name)) dropSelectTab(name.slice(4));
}
setInterval(() => { if (!stopped) refreshSelects(); }, 3000);
window.addEventListener("hashchange", async () => {
  const name = location.hash.slice(1);
  if (name.startsWith("sel-") && !$("panel-" + name)) await refreshSelects();
  if (name && name !== current) showTab(name);
});

// ---- table tabs: a mapping or alias table, listed; "+" adds, × deletes, a click edits ----
class TableView {
  constructor(panel, name) {
    this.panel = panel; this.name = name; this.rows = []; this.total = 0; this.gen = 0; this.query = ""; this.sort = ""; this.desc = false; this.busy = false;
    panel.appendChild($("tabletpl").content.cloneNode(true));
    const q = (c) => panel.querySelector("." + c);
    this.el = { q: q("tq"), count: q("tcount"), help: q("thelp"), box: q("tbox"), table: q("ttable"), more: q("tmore") };
    let typing;
    this.el.q.addEventListener("input", () => { clearTimeout(typing); typing = setTimeout(() => { this.query = this.el.q.value.trim(); this.load(true); }, 300); });
    this.el.box.addEventListener("scroll", () => { const b = this.el.box; if (this.rows.length < this.total && b.scrollTop + b.clientHeight > b.scrollHeight - 400) this.load(false); });
    q("tadd").onclick = () => this.editRow(null);
    this.addBtn = q("tadd");
    this.el.table.addEventListener("click", (e) => {
      const del = e.target.closest("button[data-del]");
      const tr = e.target.closest("tbody tr[data-i]");
      if (!tr) return;
      const row = this.rows[+tr.dataset.i];
      if (del) { e.stopPropagation(); this.deleteRow(row); } else this.editRow(row);
    });
    this.started = false;
  }
  show() { if (!this.started) { this.started = true; this.load(true); } this.el.q.focus(); }
  async load(reset) {
    if (this.busy && !reset) return;
    const my = reset ? ++this.gen : this.gen; this.busy = true;
    const p = new URLSearchParams({ q: this.query, sort: this.sort, desc: this.desc ? "1" : "0", from: reset ? 0 : this.rows.length, n: 300 });
    try {
      const d = await get("/api/table/" + this.name + "?" + p, "json");
      if (my !== this.gen) return;
      this.def = d.table; this.total = d.total;
      this.el.help.textContent = d.table.help + (d.table.readonly ? " (Derived data: read-only.)" : "");
      this.addBtn.hidden = !!d.table.readonly;
      const got = d.rows.map((r) => Object.fromEntries(d.table.columns.map((c, i) => [c, r[i]])));
      this.rows = reset ? got : this.rows.concat(got);
      this.render();
    } catch (e) { lost(e); } finally { if (my === this.gen) this.busy = false; }
  }
  render() {
    const cols = this.def.columns;
    this.el.table.querySelector("thead tr").innerHTML = cols.map((c) => '<th data-col="' + esc(c) + '" style="cursor:pointer">' + esc(c) +
      (this.sort === c ? (this.desc ? " ▼" : " ▲") : "") + "</th>").join("") + "<th></th>";
    for (const th of this.el.table.querySelectorAll("th[data-col]")) th.onclick = () => {
      if (this.sort === th.dataset.col) this.desc = !this.desc; else { this.sort = th.dataset.col; this.desc = false; }
      this.load(true);
    };
    this.el.table.querySelector("tbody").innerHTML = this.rows.map((r, i) => '<tr data-i="' + i + '" style="cursor:pointer">' +
      cols.map((c) => '<td class="' + (/key|alias|hint|field/.test(c) ? "key" : "") + '">' + esc((r[c] || "").length > 300 ? r[c].slice(0, 300) + "…" : r[c]) + "</td>").join("") +
      '<td style="width:32px">' + (this.def.readonly ? "" : '<button class="plain" data-del="1" title="Delete this row">×</button>') + "</td></tr>").join("");
    this.el.count.textContent = this.total.toLocaleString() + " rows" + (this.query ? " match" : "");
    this.el.more.textContent = this.rows.length < this.total ? "Scroll for more (" + this.rows.length.toLocaleString() + " shown)…" : "";
  }
  editRow(row) {
    const cols = this.def.columns;
    if (this.def.readonly) {
      if (row) popup(this.def.title, '<table class="edit">' + cols.map((c) => '<tr><td class="field">' + esc(c) + '</td><td class="qbib">' + esc(row[c]) + "</td></tr>").join("") + "</table>", false);
      return;
    }
    popup((row ? "Change a row — " : "Add a row — ") + this.def.title, '<p class="muted" style="font-size:13px">' + esc(this.def.help) + "</p>" +
      '<table class="edit">' + cols.map((c) => '<tr><td class="field">' + esc(c) + '</td><td><textarea class="edval" rows="1" data-col="' + esc(c) + '">' +
        esc(row ? row[c] : "") + "</textarea></td></tr>").join("") + "</table>" +
      '<div class="qactions"><button class="action" id="tsave">' + (row ? "Save" : "Add") + "</button>" +
      (row ? '<button class="plain" id="tdel">Delete</button>' : "") + '<span style="flex:1"></span><button class="plain" id="tcancel">Cancel</button></div>' +
      '<div class="muted" id="tmsg" style="margin-top:8px"></div>', false);
    $("tcancel").onclick = closePopup;
    if (row) $("tdel").onclick = () => this.deleteRow(row);
    $("tsave").onclick = async () => {
      const vals = {};
      for (const t of $("mbody").querySelectorAll("textarea[data-col]")) vals[t.dataset.col] = t.value.trim();
      await this.change(row ? { op: "update", row: vals, old: row } : { op: "add", row: vals });
    };
    const first = $("mbody").querySelector("textarea"); if (first) first.focus();
  }
  async deleteRow(row) {
    if (!confirm("Delete this row from " + this.def.title + "?\n\n" + this.def.columns.map((c) => c + ": " + row[c]).join("\n"))) return;
    await this.change({ op: "delete", row });
  }
  async change(edit) {
    if ($("tmsg")) $("tmsg").textContent = "Saving…";
    try {
      const r = await fetch(BASE + "/api/table/" + this.name, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(edit) });
      if (!r.ok) { alert(await r.text()); return; }
      const d = await r.json();
      if (!d.ok) { if ($("tmsg")) $("tmsg").textContent = d.message; else alert(d.message); return; }
      closePopup(); toast(d.message); this.load(true);
    } catch (e) { lost(e); }
  }
}
// The Tables tab: every table (but the entries themselves), grouped; a table chosen there
// gets a tab in the tab bar (the choice is kept in the preferences).
let tableDefs = [];
const shownTables = () => load("tables", ["field_mappings", "name_forms", "old_keys", "key_aliases"]);
function addTableTab(name) {
  const def = tableDefs.find((t) => t.name === name);
  if (!def || $("panel-tbl-" + name)) return;
  const b = document.createElement("button");
  b.dataset.tab = "tbl-" + name; b.className = "seltab";
  b.innerHTML = esc(def.title) + '<span class="tabx" title="Close this tab (it can be opened again in the Tables tab)">×</span>';
  $("tabs").appendChild(b); // arrangeTabs puts it after the Tables tab
  const panel = document.createElement("section");
  panel.className = "panel fill"; panel.id = "panel-tbl-" + name; panel.hidden = true;
  $("panel-tables").parentNode.appendChild(panel);
  const v = new TableView(panel, name);
  v.closeSelect = () => { save("tables", shownTables().filter((n) => n !== name)); dropTableTab(name); renderTablesTab(); };
  views["tbl-" + name] = v;
  onShow["tbl-" + name] = () => v.show();
}
function dropTableTab(name) {
  const b = document.querySelector('.tabs button[data-tab="tbl-' + name + '"]');
  if (b) b.remove();
  if ($("panel-tbl-" + name)) $("panel-tbl-" + name).remove();
  delete views["tbl-" + name]; delete onShow["tbl-" + name];
  if (current === "tbl-" + name) showTab("tables");
}
function renderTablesTab() {
  const shown = new Set(shownTables()), groups = [];
  for (const t of tableDefs) { if (!groups.length || groups[groups.length - 1].name !== t.group) groups.push({ name: t.group, list: [] }); groups[groups.length - 1].list.push(t); }
  // A card per group, its name on a line of its own: the buttons wrap within it.
  $("tablelist").innerHTML = groups.map((g) => '<div class="card"><h2>' + esc(g.name) + '</h2><div style="display:flex;flex-wrap:wrap;gap:6px">' +
    g.list.map((t) => '<button class="toggle' + (shown.has(t.name) ? " on" : "") + '" data-tbl="' + esc(t.name) + '" title="' + esc(t.help) + '">' + esc(t.title) + "</button>").join("") + "</div></div>").join("");
  for (const b of $("tablelist").querySelectorAll("button[data-tbl]")) b.onclick = () => {
    const list = shownTables().filter((n) => n !== b.dataset.tbl);
    if (!b.classList.contains("on")) { list.push(b.dataset.tbl); addTableTab(b.dataset.tbl); arrangeTabs(); } else dropTableTab(b.dataset.tbl);
    save("tables", list);
    b.classList.toggle("on");
  };
}
async function setupTables() {
  try { tableDefs = await get("/api/tables", "json") || []; } catch (e) { lost(e); return; }
  // The tables renamed in step 22.4d keep their tabs.
  const renamed = { key_hints: "key_aliases", key_oldies: "old_keys" };
  if (shownTables().some((n) => renamed[n])) save("tables", shownTables().map((n) => renamed[n] || n));
  for (const name of shownTables()) addTableTab(name);
  arrangeTabs();
  renderTablesTab();
}

// ---- the Groups tab: the groups; a group chosen there gets a tab (kept in the preferences) ----
let groupList = [];
const shownGroups = () => load("grouptabs", []);
const groupTabName = (g) => "grp-" + g;
function addGroupTab(g) {
  const name = groupTabName(g);
  if (views[name]) return;
  const b = document.createElement("button");
  b.dataset.tab = name; b.className = "seltab";
  b.innerHTML = (isPluginCollection(g) ? "Collection: " + esc(collectionValue(g)) : "Group: " + esc(g)) + '<span class="tabx" title="Close this tab (it can be opened again in the Groups tab)">×</span>';
  $("tabs").appendChild(b);
  const panel = document.createElement("section");
  panel.className = "panel fill"; panel.id = "panel-" + name; panel.hidden = true;
  document.querySelector("main").appendChild(panel);
  views[name] = new SearchView(panel, null, g);
  onShow[name] = () => views[name].show();
}
function dropGroupTab(g) {
  const name = groupTabName(g);
  const b = document.querySelector('.tabs button[data-tab="' + CSS.escape(name) + '"]');
  if (b) b.remove();
  if ($("panel-" + name)) $("panel-" + name).remove();
  delete views[name]; delete onShow[name];
  if (current === name) showTab("groups");
}
function openGroupTab(g) {
  g = g.trim();
  if (!g) return;
  if (!shownGroups().includes(g)) save("grouptabs", [...shownGroups(), g]);
  addGroupTab(g); arrangeTabs(); renderGroupsTab(); renderPluginGroups(); showTab(groupTabName(g));
}
function renderGroupsTab() {
  const shown = new Set(shownGroups());
  $("grouplist").innerHTML = groupList.length ? groupList.map((g) => '<button class="toggle' + (shown.has(g.name) ? " on" : "") + '" data-grp="' + esc(g.name) + '">' + esc(g.name) +
    ' <span class="muted">' + g.n + "</span></button>").join("") : '<p class="muted">No groups yet.</p>';
  for (const b of $("grouplist").querySelectorAll("button[data-grp]")) b.onclick = () => {
    const g = b.dataset.grp;
    if (shown.has(g)) { views[groupTabName(g)] ? showTab(groupTabName(g)) : openGroupTab(g); } else openGroupTab(g);
  };
}
async function groupsChanged() {
  try { groupList = await get("/api/groups", "json") || []; } catch (e) { return; }
  renderGroupsTab();
  renderPluginGroups();
}
// A plugin's collections (Zotero's collections, reposiTUm's status; v30.456): a frame per
// field in the Collections tab; a value opens as a group's tab, its name "<field>=<value>"
// (web_groups.go, pluginGroupOf). Fixed: its members are set where they come from.
let pluginCollections = {}; // "<field>=<value>" → {plugin, label, fixed, n}
const isPluginCollection = (g) => /^[a-z0-9_]+=./.test(g);
const collectionValue = (g) => g.slice(g.indexOf("=") + 1);
async function renderPluginGroups() {
  let frames = [];
  try { frames = await get("/api/plugingroups", "json") || []; } catch (e) { return; }
  pluginCollections = {};
  for (const f of frames) for (const v of f.values) pluginCollections[f.field + "=" + v.name] = { plugin: f.plugin, label: f.label, fixed: !!v.fixed, n: v.n };
  const shown = new Set(shownGroups());
  $("plugingroups").innerHTML = frames.map((f) => '<div class="card"><h2>' + esc(f.plugin) + ' <span class="muted" style="font-weight:normal;font-size:13px">' + esc(f.label) +
    (f.fixed ? " (members set in " + esc(f.plugin) + ")" : "") + "</span></h2>" +
    '<div style="display:flex;flex-wrap:wrap;gap:6px">' + (f.values.length ? f.values.map((v) => { const ref = f.field + "=" + v.name;
      return '<button class="toggle' + (shown.has(ref) ? " on" : "") + '" data-pg="' + esc(ref) + '">' + esc(v.name) + ' <span class="muted">' + v.n + "</span></button>"; }).join("") : '<p class="muted">None yet.</p>') + "</div></div>").join("");
  for (const b of $("plugingroups").querySelectorAll("button[data-pg]")) b.onclick = () => {
    const g = b.dataset.pg;
    views[groupTabName(g)] ? showTab(groupTabName(g)) : openGroupTab(g);
  };
  for (const v of Object.values(views)) if (v instanceof SearchView && v.grp && isPluginCollection(v.grp)) v.collectionState();
}
async function setupGroups() {
  for (const g of shownGroups()) addGroupTab(g);
  arrangeTabs();
  $("newgroupgo").onclick = () => { openGroupTab($("newgroup").value); $("newgroup").value = ""; };
  $("newgroup").addEventListener("keydown", (e) => { if (e.key === "Enter") $("newgroupgo").click(); });
  onShow["groups"] = groupsChanged;
  await groupsChanged();
}

// ---- groups: ticked entries gather in the tray; they go into a group, out of one, or both ----
let groupTray = new Set(); // keys
function tickForGroup(keys, on) {
  for (const k of keys) if (on) groupTray.add(k); else groupTray.delete(k);
  save("grouptray", groupTray.size <= 500 ? [...groupTray] : []); // more would not fit in the preferences: not kept across a reload
  showTray();
}
// openToGroup is the form: "Add to" and "Take out of"; both together move the entries.
async function openToGroup() {
  const keys = [...groupTray];
  let counts;
  try {
    const r = await fetch(BASE + "/api/groupsof", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(keys) });
    if (!r.ok) throw new Error(await r.text());
    counts = await r.json();
  } catch (e) { lost(e); toast(String(e.message || e)); return; }
  await groupsChanged();
  const names = Object.keys(counts).sort((a, b) => a.localeCompare(b)), n = keys.length, what = n === 1 ? "1 entry" : n + " entries";
  // The group they come from: the tab's, or the only one the list is limited to.
  const v = views[current], own = v instanceof SearchView ? v.grp || (v.groups.size === 1 ? [...v.groups][0] : "") : "";
  popup("Move or add " + what + " to a group", '<table class="edit"><tr><td class="field">add to</td><td><input type="text" class="tgto" list="allgroups" autocomplete="off" placeholder="A group, or the name of a new one" ' +
    'style="width:100%;box-sizing:border-box;font:inherit;padding:6px 8px;border:1px solid var(--border);border-radius:6px;background:var(--card);color:var(--text)">' +
    '<datalist id="allgroups">' + groupList.map((g) => '<option value="' + esc(g.name) + '">').join("") + "</datalist></td></tr>" +
    '<tr><td class="field">take out of</td><td><select class="tgfrom"><option value="">(no group: only add)</option>' +
    names.map((g) => '<option value="' + esc(g) + '"' + (g === own ? " selected" : "") + ">" + esc(g) + " (" + counts[g] + " of " + n + ")</option>").join("") + "</select></td></tr></table>" +
    '<p><button class="action tggo"></button> <span class="tgsay muted"></span></p>', false);
  const q = (c) => $("mbody").querySelector("." + c), to = q("tgto"), from = q("tgfrom"), go = q("tggo"), say = q("tgsay");
  let busy = false;
  const state = () => {
    const t = to.value.trim(), f = from.value, isNew = t && !groupList.some((g) => g.name === t), target = (isNew ? "the new group " : "") + t;
    go.disabled = busy || (!t && !f) || t === f;
    go.textContent = t && f ? "Move " + what + " from " + f + " to " + target : t ? "Add " + what + " to " + target
      : f ? "Take " + counts[f] + (counts[f] === 1 ? " entry" : " entries") + " out of " + f : "Choose a group";
    if (!busy) say.textContent = t && f && t !== f && counts[f] < n ? (n - counts[f]) + " of them not in " + f + ": only added." : "";
  };
  to.addEventListener("input", state); from.addEventListener("change", state);
  to.addEventListener("keydown", (e) => { if (e.key === "Enter" && !go.disabled) go.click(); });
  go.onclick = async () => {
    const t = to.value.trim(), f = from.value;
    busy = true; state(); say.textContent = "Saving…";
    try {
      const r = await fetch(BASE + "/api/group/" + encodeURIComponent(t || f), { method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify(t ? { add: keys, from: f } : { remove: keys }) });
      if (!r.ok) throw new Error(await r.text());
      const d = await awaitSave(await r.json(), (m) => { say.textContent = m; });
      if (!d.ok) throw new Error(d.message || "not saved");
      tickForGroup(keys, false);
      toast(d.message || "Saved.");
      if (go.isConnected) closePopup();
      groupsChanged();
      for (const s of Object.values(views)) if (s instanceof SearchView && s.grp && (s.grp === t || s.grp === f)) { s.refreshRows(); s.memberInfo(); }
    } catch (e) { lost(e); busy = false; state(); say.textContent = String(e.message || e); }
  };
  state(); to.focus();
}

// ---- e-mail: ticked entries gather in the tray; the E-mail tab makes a draft of them ----
let mailTray = []; // keys, in the order ticked
function setMailTray(keys) {
  mailTray = keys; save("mailtray", mailTray); showTray();
  if (views["mail-entries"]) views["mail-entries"].load();
}
function markForMail(key) { setMailTray(mailTray.includes(key) ? mailTray.filter((k) => k !== key) : mailTray.concat([key])); }
function openMail() {
  if (!views["mail-entries"]) {
    const b = document.createElement("button");
    b.dataset.tab = "mail-entries"; b.className = "edittab";
    b.innerHTML = 'E-mail<span class="tabx" title="Close this tab">×</span>';
    $("tabs").appendChild(b); arrangeTabs();
    const panel = document.createElement("section");
    panel.className = "panel"; panel.id = "panel-mail-entries"; panel.hidden = true;
    document.querySelector("main").appendChild(panel);
    views["mail-entries"] = new MailView(panel);
  } else views["mail-entries"].load();
  closePopup();
  showTab("mail-entries");
}
const megabytes = (n) => (n / 1048576).toFixed(1) + " MB";
class MailView {
  constructor(panel) {
    this.panel = panel; this.gen = 0; this.facts = null; this.saving = false; this.nameDraft();
    panel.innerHTML = '<div class="narrow"><div class="card"><h2>E-mail</h2><p class="muted mwhere"></p><table class="edit">' +
      '<tr><td class="field">to</td><td><textarea rows="1" class="mto" placeholder="Addresses, with commas between them (may stay empty)"></textarea></td></tr>' +
      '<tr><td class="field">subject</td><td><textarea rows="1" class="msubject"></textarea></td></tr>' +
      '<tr><td class="field">text</td><td><textarea rows="6" class="mtext"></textarea><pre class="muted msigtext" style="white-space:pre-wrap;font:inherit;margin:4px 0 0 8px"></pre></td></tr>' +
      '<tr><td class="field">from</td><td><select class="mfrom"></select> <label><input type="checkbox" class="msigned" checked> with its signature</label></td></tr>' +
      '<tr><td class="field">include</td><td><div class="mopts">' +
      '<label><input type="checkbox" class="mbibtext"> BibTeX in the text</label><br>' +
      '<label><input type="checkbox" class="mbibfile"> BibTeX as an attachment (references.bib)</label><br>' +
      '<label><input type="checkbox" class="mpdfs"> PDFs as attachments</label> <span class="muted mpdfinfo"></span></div></td></tr></table>' +
      '<p><button class="action msave">Save as draft</button> <button class="plain mnew" disabled title="Empties to, subject and text, and keeps the entries. The draft you saved stays.">New e-mail</button> <button class="plain mclosetab">Close</button> <span class="msay"></span></p></div>' +
      '<div class="card"><h2>Entries</h2><div class="mentries"></div></div></div>';
    const q = (c) => panel.querySelector("." + c);
    this.q = q;
    const opts = load("mailoptions", { bibfile: true });
    for (const o of ["bibtext", "bibfile", "pdfs"]) {
      q("m" + o).checked = !!opts[o];
      q("m" + o).onchange = () => { save("mailoptions", { bibtext: q("mbibtext").checked, bibfile: q("mbibfile").checked, pdfs: q("mpdfs").checked }); this.state(); };
    }
    q("mfrom").onchange = q("msigned").onchange = () => this.showSignature();
    q("msave").onclick = () => this.save();
    q("mnew").onclick = () => {
      for (const c of ["mto", "msubject", "mtext"]) q(c).value = "";
      q("msay").textContent = ""; this.nameDraft(); this.state();
    };
    q("mclosetab").onclick = () => this.close();
    q("mentries").addEventListener("click", (e) => {
      const x = e.target.closest("button[data-mailoff]"), a = e.target.closest("a[data-mailentry]");
      if (x) markForMail(x.dataset.mailoff);
      else if (a) { e.preventDefault(); openEntry(a.dataset.mailentry); }
    });
    this.load();
  }
  // nameDraft starts another e-mail: saving the same one again replaces its draft.
  nameDraft() {
    this.draft = [...crypto.getRandomValues(new Uint8Array(16))].map((b) => b.toString(16).padStart(2, "0")).join("");
    this.saved = false;
  }
  async load() {
    const my = ++this.gen;
    if (!mailTray.length) this.nameDraft();
    let d; try { d = await get("/api/mail?keys=" + encodeURIComponent(mailTray.join(",")), "json"); } catch (e) { lost(e); return; }
    if (my !== this.gen) return;
    this.facts = d;
    this.q("mwhere").textContent = d.problem ? "Not possible yet: " + d.problem
      : d.lukani ? "Goes as a draft to your mailbox, through Lukani. Finish and send it in your mail program."
      : "Goes as a draft to your mailbox. Finish and send it in your mail program.";
    const from = this.q("mfrom"), usual = d.identities.find((x) => x.usual), chosen = from.options.length ? from.value : usual ? usual.label : "";
    from.innerHTML = (usual ? "" : '<option value="">(the usual one)</option>') + d.identities.map((x) => '<option value="' + esc(x.label) + '"' + (x.label === chosen ? " selected" : "") + ">" + esc(x.label ? x.label + ": " + x.from : x.from) + "</option>").join("");
    this.showSignature();
    this.q("mentries").innerHTML = d.entries.length ? '<table class="list">' + d.entries.map((x) => '<tr><td><a href="#" data-mailentry="' + esc(x.key) + '">' + esc(x.name) + "</a></td><td>" +
      (x.found ? esc(x.title) : '<span class="muted">(gone)</span>') + '</td><td class="muted" style="white-space:nowrap">' + (x.pdf ? "PDF, " + megabytes(x.pdf) : "no PDF") +
      '</td><td><button class="plain" data-mailoff="' + esc(x.key) + '" title="Take it out of the e-mail">×</button></td></tr>').join("") + "</table>"
      : '<p class="muted">No entries. Tick "Prepare e-mail" in a search tab, and then the entries.</p>';
    this.state();
  }
  // showSignature shows the signature that goes below the text.
  showSignature() {
    const of = this.facts && this.facts.identities.find((x) => x.label === this.q("mfrom").value);
    this.q("msigtext").textContent = this.q("msigned").checked && of ? of.signature || "(no signature to show)" : "";
  }
  // state shows what the PDFs come to, and whether the draft can be made.
  state() {
    const d = this.facts; if (!d) return;
    const pdfs = d.entries.filter((x) => x.pdf), size = pdfs.reduce((s, x) => s + x.pdf, 0), without = d.entries.length - pdfs.length;
    const info = this.q("mpdfinfo");
    info.textContent = "(" + pdfs.length + (pdfs.length === 1 ? " PDF, " : " PDFs, ") + megabytes(size) + (pdfs.length > d.loose ? ", in papers.zip" : "") +
      (without ? "; " + without + " without a PDF" : "") + ")" + (this.q("mpdfs").checked && size > d.large ? " Large: many mail servers refuse this." : "");
    info.style.color = this.q("mpdfs").checked && size > d.large ? "var(--danger)" : "";
    this.q("mnew").disabled = this.saving || !this.saved;
    const any = this.q("mbibtext").checked || this.q("mbibfile").checked || (this.q("mpdfs").checked && pdfs.length > 0);
    this.q("msave").disabled = this.saving || !!d.problem || !d.entries.length || !any;
    this.q("msave").title = any ? "" : "Choose at least one to include";
  }
  async save() {
    this.saving = true; this.state();
    const q = this.q, say = q("msay");
    say.style.color = ""; say.textContent = "Saving the draft…";
    try {
      const r = await fetch(BASE + "/api/mail", { method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ to: q("mto").value, subject: q("msubject").value, text: q("mtext").value, keys: mailTray, identity: q("mfrom").value, signed: q("msigned").checked, draft: this.draft,
          bib_in_text: q("mbibtext").checked, bib_file: q("mbibfile").checked, pdfs: q("mpdfs").checked }) });
      say.textContent = await r.text();
      if (r.ok) this.saved = true; else say.style.color = "var(--danger)";
    } catch (e) { say.textContent = ""; lost(e); }
    this.saving = false; this.state();
  }
  close() {
    const b = document.querySelector('.tabs button[data-tab="mail-entries"]');
    if (b) b.remove();
    this.panel.remove(); delete views["mail-entries"];
    if (current === "mail-entries") showTab("search");
  }
  closeSelect() { this.close(); }
}

// ---- merging: marked entries or authors gather in a tray; the Merge tab compares them ----
let mergeTray = { entries: [], authors: [] };
function trayHTML() {
  const part = (kind, one, more) => mergeTray[kind].length ? '<span class="part"><b>' + mergeTray[kind].length + "</b> " +
    (mergeTray[kind].length === 1 ? one : more) + ' <button class="plain" data-tray="compare" data-kind="' + kind + '">Compare</button>' +
    '<button class="plain" data-tray="clear" data-kind="' + kind + '">Clear</button></span>' : "";
  return (mergeTray.entries.length || mergeTray.authors.length ? '<span class="muted">To merge:</span>' + part("entries", "entry", "entries") + part("authors", "contributor", "contributors") : "") +
    (mailTray.length ? '<span class="muted">To e-mail:</span><span class="part"><b>' + mailTray.length + "</b> " + (mailTray.length === 1 ? "entry" : "entries") +
      ' <button class="plain" data-tray="compose">Compose…</button><button class="plain" data-tray="clearmail">Clear</button></span>' : "") +
    (groupTray.size ? '<span class="muted">To a group:</span><span class="part"><b>' + groupTray.size + "</b> " + (groupTray.size === 1 ? "entry" : "entries") +
      ' <button class="plain" data-tray="togroup">Move/add…</button><button class="plain" data-tray="cleargroup">Clear</button></span>' : "");
}
function showTray() {
  let t = $("tray");
  if (!t) { t = document.createElement("div"); t.id = "tray"; document.body.appendChild(t);
    t.addEventListener("click", (e) => { const b = e.target.closest("button[data-tray]"); if (!b) return;
      if (b.dataset.tray === "compose") openMail();
      else if (b.dataset.tray === "togroup") openToGroup();
      else if (b.dataset.tray === "cleargroup") tickForGroup([...groupTray], false);
      else if (b.dataset.tray === "clearmail") setMailTray([]);
      else if (b.dataset.tray === "clear") { mergeTray[b.dataset.kind] = []; save("mergetray", mergeTray); showTray(); }
      else openMerge(b.dataset.kind); }); }
  t.innerHTML = trayHTML();
  t.className = mergeTray.entries.length || mergeTray.authors.length || mailTray.length || groupTray.size ? "show" : "";
  showMergeState();
}
// showMergeState puts the tray in the Search tab's merge ticks and enables the pop-ups'
// Merge buttons (two or more marked).
function showMergeState() {
  for (const box of document.querySelectorAll("input.mergetick")) box.checked = mergeTray.entries.includes(box.closest("tr[data-key]").dataset.key);
  for (const box of document.querySelectorAll("input.grouptick")) box.checked = groupTray.has(box.closest("tr[data-key]").dataset.key);
  for (const v of Object.values(views)) if (v instanceof SearchView) { // the header's tick: on when all shown are ticked
    const all = v.el.grid.querySelector(".groupallticks");
    if (all) all.checked = v.rows.length > 0 && v.rows.every((r) => groupTray.has(r.k));
  }
  for (const box of document.querySelectorAll("input.mailtick")) box.checked = mailTray.includes(box.closest("tr[data-key]").dataset.key);
  for (const b of document.querySelectorAll("button[data-mergenow]")) {
    const n = mergeTray[b.dataset.mergenow].length;
    b.disabled = n < 2;
    b.textContent = n >= 2 ? "Merge (" + n + ")" : "Merge";
  }
}
function markForMerge(kind, key) {
  const list = mergeTray[kind];
  if (list.includes(key)) { mergeTray[kind] = list.filter((k) => k !== key); toast("Taken out of the merge tray: " + key); }
  else { list.push(key); toast((kind === "entries" ? "Entry " : "Contributor ") + key + " marked for merge (" + list.length + ")"); }
  save("mergetray", mergeTray); showTray();
  for (const v of Object.values(views)) if (v instanceof MergeView && v.kind === kind) v.load();
}
class MergeView {
  constructor(panel, kind) { this.panel = panel; this.kind = kind; this.target = pendingMergeTarget; pendingMergeTarget = ""; this.load(); }
  async load() {
    const keys = mergeTray[this.kind];
    if (!keys.length) { this.panel.innerHTML = '<p class="muted">Nothing marked. Mark ' + this.kind + ' with "Mark for merge" in their pop-ups.</p>'; return; }
    let items = [];
    try { items = await get("/api/compare?kind=" + this.kind + "&keys=" + encodeURIComponent(keys.join(",")), "json"); } catch (e) { lost(e); return; }
    if (!this.target || !keys.includes(this.target)) { // the default one to keep
      const score = (it) => this.kind === "authors" ? (+it.fields.entries || 0) + (it.fields.orcid ? 1e6 : 0) : Object.keys(it.fields).length + (it.fields.dblp ? 1000 : 0);
      this.target = items.slice().sort((a, b) => score(b) - score(a))[0].key;
    }
    const order = this.kind === "authors" ? ["name", "orcid", "dblp", "name forms", "entries"]
      : ["entrytype", "author", "editor", "title", "booktitle", "journal", "crossref", "year", "volume", "number", "pages", "doi", "dblp", "preferredalias", "groups"];
    const fields = order.filter((f) => items.some((it) => it.fields[f]));
    for (const it of items) for (const f of Object.keys(it.fields).sort()) if (!fields.includes(f)) fields.push(f);
    // Where the entries have different values (more than one filled in), a choice per
    // field: one radio button per entry's value, and one for an edited value.
    const isEntries = this.kind === "entries";
    this.choices = this.choices || {};
    const differing = isEntries ? fields.filter((f) => new Set(items.map((it) => it.fields[f] || "").filter(Boolean)).size > 1) : [];
    for (const f of differing) {
      const kept = items.find((it) => it.key === this.target);
      if (!(f in this.choices)) this.choices[f] = { pick: kept && kept.fields[f] ? this.target : items.find((it) => it.fields[f]).key, edited: kept ? kept.fields[f] || "" : "" };
    }
    const head = '<tr><th></th>' + (differing.length ? '<th class="muted">edited</th>' : "") + items.map((it) => '<th><label style="cursor:pointer"><input type="radio" name="mkeep" value="' + esc(it.key) + '"' +
      (it.key === this.target ? " checked" : "") + "> keep</label> <span class=\"key\">" + esc(it.key) + '</span> <button class="plain" data-unmark="' + esc(it.key) +
      '" title="Take it out of the tray">×</button>' + (it.found ? "" : ' <span class="muted">(gone)</span>') + "</th>").join("") + "</tr>";
    const rows = fields.map((f) => {
      const vals = items.map((it) => it.fields[f] || "");
      const choose = differing.includes(f), ch = this.choices[f];
      const diff = new Set(vals).size > 1;
      const cell = (it, i) => '<td class="' + (it.key === this.target ? "kept" : "") + '">' +
        (choose && vals[i] ? '<label style="cursor:pointer;display:flex;gap:6px"><input type="radio" name="c:' + esc(f) + '" value="' + esc(it.key) + '"' +
          (ch.pick === it.key ? " checked" : "") + "><span>" + esc(vals[i]) + "</span></label>" : esc(vals[i])) + "</td>";
      const editCell = differing.length ? "<td>" + (choose ? '<label style="display:flex;gap:6px;align-items:flex-start"><input type="radio" name="c:' + esc(f) +
        '" value="__edited"' + (ch.pick === "__edited" ? " checked" : "") + '><textarea class="medit" data-field="' + esc(f) + '" rows="1" style="flex:1;font:12.5px ui-monospace, Menlo, monospace;padding:3px 6px;border:1px solid var(--border);border-radius:6px;background:var(--card);color:var(--text)">' +
        esc(ch.edited) + "</textarea></label>" : "") + "</td>" : "";
      return '<tr class="' + (diff ? "diff" : "") + '"><td class="f">' + esc(f) + "</td>" + editCell + items.map(cell).join("") + "</tr>";
    }).join("");
    this.panel.innerHTML = '<div class="editbar"><b>Merge ' + (this.kind === "authors" ? "contributors" : this.kind) + '</b><span class="muted">' + items.length + " marked" +
      (differing.length ? "; choose a value where they differ (" + differing.length + ")" : "") + "</span>" +
      '<button class="action" id="mgo">Merge into the kept one</button><button class="plain" id="mclose2">Close</button></div>' +
      '<div class="card" style="overflow:auto"><table class="compare">' + head + rows + "</table></div>" +
      '<p class="muted" style="font-size:13px">The others are merged into the one kept: the values chosen above, their other fields where it has none, their groups and PDFs; their keys stay as old keys' +
      (this.kind === "authors" ? " (their ids and name forms go to the one kept)" : "") + ". Anything still differing comes up as a question in the Dialogue tab.</p>";
    for (const r of this.panel.querySelectorAll('input[type=radio][name^="c:"]')) r.onchange = () => { this.choices[r.name.slice(2)].pick = r.value; };
    for (const t of this.panel.querySelectorAll("textarea.medit")) t.oninput = () => {
      const c = this.choices[t.dataset.field]; c.edited = t.value; c.pick = "__edited";
      const r = this.panel.querySelector('input[name="c:' + CSS.escape(t.dataset.field) + '"][value="__edited"]'); if (r) r.checked = true;
    };
    this.items = items;
    for (const r of this.panel.querySelectorAll('input[name="mkeep"]')) r.onchange = () => { this.target = r.value; this.choices = {}; this.load(); };
    for (const b of this.panel.querySelectorAll("button[data-unmark]")) b.onclick = () => markForMerge(this.kind, b.dataset.unmark);
    this.panel.querySelector("#mclose2").onclick = () => this.close();
    this.panel.querySelector("#mgo").onclick = () => this.merge(items);
  }
  // chosenValues: field → the value chosen (an entry's, or the edited one).
  chosenValues(items) {
    const out = {};
    for (const [f, c] of Object.entries(this.choices || {})) {
      if (c.pick === "__edited") out[f] = c.edited;
      else { const it = items.find((x) => x.key === c.pick); if (it && it.fields[f]) out[f] = it.fields[f]; }
    }
    return out;
  }
  async merge(items) {
    if (items.length < 2) { alert("Mark at least two to merge."); return; }
    if (!confirm("Merge " + (items.length - 1) + " into " + this.target + "?")) return;
    try {
      const r = await fetch(BASE + "/api/merge", { method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ kind: this.kind, keys: items.map((it) => it.key), target: this.target, choices: this.chosenValues(items) }) });
      if (!r.ok) { alert(await r.text()); return; }
    } catch (e) { lost(e); return; }
    mergeTray[this.kind] = []; save("mergetray", mergeTray); showTray();
    this.close();
    showTab("activity");
  }
  close() {
    const name = "merge-" + this.kind;
    const b = document.querySelector('.tabs button[data-tab="' + name + '"]');
    if (b) b.remove();
    this.panel.remove(); delete views[name];
    if (current === name) showTab("search");
  }
  closeSelect() { this.close(); }
}
// #merge-entries=k1,k2 (from a command line: bib.merge): those entries in the tray, the
// last one kept, the Merge tab open.
function openMergeFromHash(hash) {
  const m = hash.match(/^#merge-(entries|authors)(?:=(.*))?$/);
  if (!m) return;
  const kind = m[1];
  if (m[2]) {
    const keys = decodeURIComponent(m[2]).split(",").filter(Boolean);
    mergeTray[kind] = keys; save("mergetray", mergeTray); showTray();
    if (views["merge-" + kind]) views["merge-" + kind].target = keys[keys.length - 1];
    pendingMergeTarget = keys[keys.length - 1];
  }
  if (!current) showTab("search");
  openMerge(kind);
}
let pendingMergeTarget = "";
window.addEventListener("hashchange", () => { if (/^#merge-(entries|authors)=/.test(location.hash)) openMergeFromHash(location.hash); });
function openMerge(kind) {
  const name = "merge-" + kind;
  if (!views[name]) {
    const b = document.createElement("button");
    b.dataset.tab = name; b.className = "edittab";
    b.innerHTML = "Merge " + kind + '<span class="tabx" title="Close this tab">×</span>';
    $("tabs").appendChild(b); arrangeTabs();
    const panel = document.createElement("section");
    panel.className = "panel"; panel.id = "panel-" + name; panel.hidden = true;
    document.querySelector("main").appendChild(panel);
    views[name] = new MergeView(panel, kind);
  } else views[name].load();
  closePopup();
  showTab(name);
}

// ---- edit tabs (22.3c): an entry's form; Save runs bib.field (-set_field) per change ----
class EditView {
  constructor(panel, key) { this.panel = panel; this.key = key; this.orig = null; this.load(); }
  async load(message) {
    try { this.panel.innerHTML = await get("/frag/edit/" + encodeURIComponent(this.key)); }
    catch (e) { lost(e); this.panel.innerHTML = '<p class="muted">' + esc(e.message || e) + "</p>"; return; }
    const q = (c) => this.panel.querySelector("." + c);
    this.orig = JSON.parse(q("edstate").dataset.state);
    const alias = this.orig.fields.preferredalias; // the tab is named by the alias, when there is one
    const tab = document.querySelector('.tabs button[data-tab="' + CSS.escape("edit-" + this.key) + '"]');
    if (tab && alias) tab.innerHTML = "Edit: " + esc(alias) + '<span class="tabx" title="Close this tab">×</span>';
    if (message) this.say(message.text, message.output);
    q("edsave").onclick = () => this.save();
    q("edrevert").onclick = () => { if (!this.dirty() || confirm("Undo your changes to " + this.key + "?")) this.load(); };
    q("edclose").onclick = () => this.close();
    this.panel.addEventListener("input", () => this.mark());
    this.panel.addEventListener("change", () => this.mark());
    this.panel.querySelectorAll(".edremove").forEach((b) => b.onclick = () => { b.closest("tr").classList.add("removed"); this.mark(); });
    // The fields to add follow the entry type: those allowed for it, less those the entry has.
    const fillAddable = () => {
      const byType = JSON.parse(q("edadd").dataset.bytype || "{}"), sel = q("edadd");
      const have = new Set([...this.panel.querySelectorAll("table.edit tr[data-field]:not(.removed)")].map((tr) => tr.dataset.field));
      sel.innerHTML = '<option value="">Add a field…</option>' + (byType[q("edtype").value] || []).filter((f) => !have.has(f)).map((f) => "<option>" + esc(f) + "</option>").join("");
    };
    q("edtype").addEventListener("change", fillAddable);
    q("edadd").onchange = () => {
      const f = q("edadd").value; if (!f) return;
      q("edadd").querySelector('option[value="' + CSS.escape(f) + '"], option:checked').remove();
      q("edadd").value = "";
      const tr = document.createElement("tr");
      tr.dataset.field = f;
      tr.innerHTML = '<td class="field">' + esc(f) + '</td><td><textarea class="edval" rows="1"></textarea></td><td style="width:32px"><button class="plain edremove" title="Remove this field">×</button></td>';
      tr.querySelector(".edremove").onclick = () => { tr.remove(); this.mark(); };
      this.panel.querySelector("table.edit").appendChild(tr);
      tr.querySelector("textarea").focus();
    };
    const addGroup = (g) => {
      g = g.trim(); if (!g || this.groups().includes(g)) return;
      const c = document.createElement("span");
      c.className = "groupchip"; c.dataset.group = g;
      c.innerHTML = esc(g) + '<button title="Remove from this group">×</button>';
      q("edgroups").appendChild(c); this.mark();
    };
    q("edgroups").addEventListener("click", (e) => { const b = e.target.closest("button"); if (b) { b.closest(".groupchip").remove(); this.mark(); } });
    q("edgroupadd").onchange = () => { addGroup(q("edgroupadd").value); q("edgroupadd").value = ""; };
    q("edgroupnew").onkeydown = (e) => { if (e.key === "Enter") { addGroup(q("edgroupnew").value); q("edgroupnew").value = ""; } };
    // A plugin's field shown as groups (Zotero's collections): a card of its own, edited as the groups.
    for (const card of this.panel.querySelectorAll(".edpcard")) {
      const box = card.querySelector(".edpgroups");
      const addValue = (v) => {
        v = v.trim().replace(/,/g, ";"); if (!v || [...box.querySelectorAll(".groupchip")].some((c) => c.dataset.group === v)) return;
        const c = document.createElement("span");
        c.className = "groupchip"; c.dataset.group = v;
        c.innerHTML = esc(v) + '<button title="Take it out">×</button>';
        box.appendChild(c); this.mark();
      };
      box.addEventListener("click", (e) => { const b = e.target.closest("button"); if (b) { b.closest(".groupchip").remove(); this.mark(); } });
      const sel = card.querySelector(".edpgroupadd"), inp = card.querySelector(".edpgroupnew");
      sel.onchange = () => { addValue(sel.value); sel.value = ""; };
      inp.onkeydown = (e) => { if (e.key === "Enter") { addValue(inp.value); inp.value = ""; } };
    }
    q("edabstract").onclick = () => this.showAbstract();
    if (this.wantAbstract) { this.wantAbstract = false; this.showAbstract(); }
    this.mark();
  }
  groups() { return [...this.panel.querySelectorAll(".edgroups .groupchip")].map((c) => c.dataset.group).sort(); }
  collect() {
    const st = { type: this.panel.querySelector(".edtype").value, fields: {}, groups: this.groups() };
    for (const tr of this.panel.querySelectorAll("table.edit tr[data-field]")) {
      if (tr.classList.contains("removed")) continue;
      const v = tr.querySelector("textarea").value.trim();
      if (v !== "") st.fields[tr.dataset.field] = v;
    }
    for (const card of this.panel.querySelectorAll(".edpcard")) { // a plugin's field shown as groups
      const v = [...card.querySelectorAll(".edpgroups .groupchip")].map((c) => c.dataset.group).join(", ");
      if (v !== "") st.fields[card.dataset.pgfield] = v;
    }
    return st;
  }
  dirty() {
    if (!this.orig) return false;
    const now = this.collect(), o = this.orig;
    if (now.type !== o.type || now.groups.join("\n") !== [...o.groups].sort().join("\n")) return true;
    const keys = new Set([...Object.keys(now.fields), ...Object.keys(o.fields)]);
    for (const k of keys) if ((now.fields[k] || "") !== (o.fields[k] || "")) return true;
    return false;
  }
  // markMisfits marks the fields that the chosen entry type does not have, and counts them.
  markMisfits() {
    const type = this.panel.querySelector(".edtype").value, byType = JSON.parse(this.panel.querySelector(".edadd").dataset.bytype || "{}");
    let n = 0;
    for (const tr of this.panel.querySelectorAll("table.edit tr[data-field]")) {
      const fits = tr.dataset.fit !== undefined ? tr.dataset.fit.split(" ").includes(type) : (byType[type] || []).includes(tr.dataset.field);
      const misfit = !fits && !tr.classList.contains("removed");
      tr.classList.toggle("misfit", misfit);
      let note = tr.querySelector(".nofit");
      if (!misfit) { if (note) note.remove(); continue; }
      n++;
      if (!note) { note = document.createElement("div"); note.className = "nofit"; tr.querySelector("td.field").appendChild(note); }
      note.textContent = "not a field of " + type;
    }
    return n;
  }
  mark() { // a changed field in orange; the count in the bar
    if (!this.orig) return;
    const misfits = this.markMisfits();
    for (const tr of this.panel.querySelectorAll("table.edit tr[data-field]")) {
      const v = tr.querySelector("textarea").value.trim();
      tr.classList.toggle("changed", tr.classList.contains("removed") || v !== (this.orig.fields[tr.dataset.field] || ""));
    }
    if (this.dirty()) this.say("Changes not saved." + (misfits ? " " + misfits + (misfits === 1 ? " field does" : " fields do") + " not fit this entry type." : ""));
    else if (this.panel.querySelector(".edmsg").dataset.sticky !== "1") this.say("");
  }
  say(text, output) {
    const m = this.panel.querySelector(".edmsg");
    m.textContent = text || "";
    m.dataset.sticky = output !== undefined ? "1" : "";
    let pre = this.panel.querySelector("pre.edout");
    if (output) {
      if (!pre) { pre = document.createElement("pre"); pre.className = "edout"; this.panel.querySelector(".editbar").appendChild(pre); }
      pre.textContent = output;
    } else if (pre) pre.remove();
  }
  // showAbstract brings up the abstract's box (added when the entry has none), large.
  showAbstract() {
    let tr = this.panel.querySelector('table.edit tr[data-field="abstract"]');
    if (tr && tr.classList.contains("removed")) tr.classList.remove("removed");
    if (!tr) {
      tr = document.createElement("tr");
      tr.dataset.field = "abstract";
      tr.innerHTML = '<td class="field">abstract</td><td><textarea class="edval" rows="8"></textarea></td><td style="width:32px"><button class="plain edremove" title="Remove this field">×</button></td>';
      tr.querySelector(".edremove").onclick = () => { tr.remove(); this.mark(); };
      this.panel.querySelector("table.edit").appendChild(tr);
    }
    const ta = tr.querySelector("textarea");
    ta.rows = 8; ta.scrollIntoView({ block: "center" }); ta.focus();
  }
  async save() {
    if (!this.dirty()) { this.say("Nothing changed."); return; }
    this.say("Saving…");
    try {
      const r = await fetch(BASE + "/api/edit/" + encodeURIComponent(this.key), { method: "POST",
        headers: { "Content-Type": "application/json" }, body: JSON.stringify({ orig: this.orig, new: this.collect() }) });
      if (!r.ok) { this.say(await r.text()); return; }
      const d = await awaitSave(await r.json(), (m) => this.say(m));
      await this.load({ text: d.message, output: d.output || "" });
    } catch (e) { lost(e); this.say(String(e.message || e)); }
  }
  close() {
    if (this.dirty() && !confirm("Close the edit tab of " + this.key + " without saving your changes?")) return;
    const name = "edit-" + this.key;
    const b = document.querySelector('.tabs button[data-tab="' + CSS.escape(name) + '"]');
    if (b) b.remove();
    this.panel.remove();
    delete views[name];
    keepEditTabs();
    if (current === name) showTab("search");
  }
  closeSelect() { this.close(); } // the × on the tab
}
// An author's edit tab: the stored name (the old one kept as a name form), an ORCID to add.
class AuthorEditView {
  constructor(panel, id) { this.panel = panel; this.id = id; this.load(); }
  async load(message) {
    try { this.panel.innerHTML = await get("/frag/editauthor/" + encodeURIComponent(this.id)); }
    catch (e) { lost(e); this.panel.innerHTML = '<p class="muted">' + esc(e.message || e) + "</p>"; return; }
    const q = (c) => this.panel.querySelector("." + c);
    this.origName = q("edstate").dataset.name;
    const tab = document.querySelector('.tabs button[data-tab="' + CSS.escape("author-" + this.id) + '"]');
    if (tab) tab.innerHTML = "Contributor: " + esc(this.origName) + '<span class="tabx" title="Close this tab">×</span>';
    q("edsave").onclick = () => this.save();
    // The name forms are saved at once, each change as a job (the Name forms table).
    const formChange = async (edit) => {
      try {
        const r = await fetch(BASE + "/api/table/name_forms", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(edit) });
        const d = r.ok ? await r.json() : { ok: false, message: await r.text() };
        if (!d.ok) alert(d.message); else toast(d.message);
      } catch (e) { lost(e); }
      this.load();
    };
    q("edforms").addEventListener("click", (e) => {
      const b = e.target.closest("button"); if (!b) return;
      const form = b.closest(".groupchip").dataset.form;
      if (confirm("Remove the name form " + form + "?")) formChange({ op: "delete", row: { form, id: this.id } });
    });
    const addForm = () => { const v = q("edformnew").value.trim(); if (v) formChange({ op: "add", row: { form: v, id: this.id } }); };
    q("edformadd").onclick = addForm;
    q("edformnew").onkeydown = (e) => { if (e.key === "Enter") addForm(); };
    q("edcorrect").onclick = () => {
      const good = q("edgood").value.trim();
      if (!good) { q("edgood").focus(); return; }
      if (this.dirty() && !confirm("Your unsaved changes to this contributor are lost. Go on?")) return;
      startAction("correct_name", [q("edbad").value, good]).then((ok) => { if (ok) this.load(); });
    };
    q("edrevert").onclick = () => { if (!this.dirty() || confirm("Undo your changes?")) this.load(); };
    q("edclose").onclick = () => this.close();
    this.panel.addEventListener("input", () => this.mark());
    if (message) { q("edmsg").textContent = message.text; if (message.output) { const pre = document.createElement("pre"); pre.className = "edout"; pre.textContent = message.output; q("editbar").appendChild(pre); } }
  }
  values() { return { name: this.panel.querySelector(".edname").value.trim(), orcid: this.panel.querySelector(".edorcid").value.trim() }; }
  dirty() { const v = this.values(); return v.name !== this.origName || v.orcid !== ""; }
  mark() {
    const v = this.values();
    this.panel.querySelector(".edname").closest("tr").classList.toggle("changed", v.name !== this.origName);
    this.panel.querySelector(".edorcid").closest("tr").classList.toggle("changed", v.orcid !== "");
    this.panel.querySelector(".edmsg").textContent = this.dirty() ? "Changes not saved." : "";
  }
  async save() {
    if (!this.dirty()) { this.panel.querySelector(".edmsg").textContent = "Nothing changed."; return; }
    this.panel.querySelector(".edmsg").textContent = "Saving…";
    try {
      const r = await fetch(BASE + "/api/editauthor/" + encodeURIComponent(this.id), { method: "POST",
        headers: { "Content-Type": "application/json" }, body: JSON.stringify(Object.assign({ origName: this.origName }, this.values())) });
      if (!r.ok) { this.panel.querySelector(".edmsg").textContent = await r.text(); return; }
      const d = await awaitSave(await r.json(), (m) => { this.panel.querySelector(".edmsg").textContent = m; });
      await this.load({ text: d.message, output: d.output || "" });
    } catch (e) { lost(e); this.panel.querySelector(".edmsg").textContent = String(e.message || e); }
  }
  close() {
    if (this.dirty() && !confirm("Close without saving your changes?")) return;
    const name = "author-" + this.id;
    const b = document.querySelector('.tabs button[data-tab="' + CSS.escape(name) + '"]');
    if (b) b.remove();
    this.panel.remove();
    delete views[name];
    keepEditTabs();
    if (current === name) showTab("search");
  }
  closeSelect() { this.close(); }
}
function openEditAuthor(id) {
  const name = "author-" + id;
  if (!views[name]) {
    const b = document.createElement("button");
    b.dataset.tab = name;
    b.className = "edittab";
    b.innerHTML = "Contributor: " + esc(id) + '<span class="tabx" title="Close this tab">×</span>';
    $("tabs").appendChild(b); arrangeTabs();
    const panel = document.createElement("section");
    panel.className = "panel";
    panel.id = "panel-" + name;
    panel.hidden = true;
    document.querySelector("main").appendChild(panel);
    views[name] = new AuthorEditView(panel, id);
    keepEditTabs();
  }
  closePopup();
  showTab(name);
}
function openEdit(key, abstract) {
  const name = "edit-" + key;
  if (views[name] && abstract) views[name].showAbstract();
  if (!views[name]) {
    const b = document.createElement("button");
    b.dataset.tab = name;
    b.className = "edittab";
    b.title = "Edit " + key;
    b.innerHTML = "Edit: " + esc(key) + '<span class="tabx" title="Close this tab">×</span>';
    $("tabs").appendChild(b); arrangeTabs();
    const panel = document.createElement("section");
    panel.className = "panel";
    panel.id = "panel-" + name;
    panel.hidden = true;
    document.querySelector("main").appendChild(panel);
    views[name] = new EditView(panel, key);
    keepEditTabs();
    if (abstract) views[name].wantAbstract = true;
  }
  closePopup();
  showTab(name);
}

// showAbstracts compares an entry's abstract with the others kept for it (from imports, or
// an older one): use one, drop one, or drop them all (each a task, as an edit is).
async function showAbstracts(key, box) {
  let d;
  try { d = await get("/api/abstracts/" + encodeURIComponent(key), "json"); } catch (e) { lost(e); return; }
  const when = (t) => t ? new Date(t * 1000).toLocaleDateString() : "";
  const block = (a, title, buttons) => '<div class="card absitem"><div class="line"><b>' + esc(title) + '</b><span class="muted">' + esc(a.source || "unknown source") +
    (a.when ? ", " + esc(when(a.when)) : "") + "</span>" + buttons + '</div><div style="white-space:pre-wrap;font-size:13px">' + esc(a.text) + "</div></div>";
  box.innerHTML = (d.current ? block(d.current, "The entry's abstract", "") : '<p class="muted">The entry has no abstract.</p>') +
    d.others.map((a, i) => block(a, "Other " + (i + 1), '<span style="flex:1"></span><button class="action" data-absdo="choose" data-md5="' + esc(a.md5) + '">Use this one</button><button class="plain" data-absdo="dismiss" data-md5="' + esc(a.md5) + '">Drop it</button>')).join("") +
    (d.others.length > 1 ? '<div class="line"><span style="flex:1"></span><button class="plain" data-absdo="dismiss" data-md5="all">Drop all the others</button></div>' : "") +
    '<div class="muted absmsg"></div>';
  box.hidden = false;
  for (const b of box.querySelectorAll("[data-absdo]")) b.onclick = async () => {
    const say = (m) => { box.querySelector(".absmsg").textContent = m; };
    say("Working…");
    try {
      const r = await fetch(BASE + "/api/abstracts/" + encodeURIComponent(key), { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action: b.dataset.absdo, md5: b.dataset.md5 }) });
      if (!r.ok) { say(await r.text()); return; }
      const res = await awaitSave(await r.json(), say);
      toast(res.message || "Done.");
      openEntry(key); // shown afresh
    } catch (e) { lost(e); say(String(e.message || e)); }
  };
}

// A plugin's field in an entry's pop-up (plugins.go): saved when changed.
document.addEventListener("change", async (e) => {
  const el = e.target.closest("[data-pfield]");
  if (!el) return;
  el.disabled = true;
  try {
    const r = await fetch(BASE + "/api/pluginfield/" + encodeURIComponent(el.dataset.key), { method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ field: el.dataset.pfield, value: el.value.trim() }) });
    if (!r.ok) { toast(await r.text()); return; }
    const d = await awaitSave(await r.json(), () => {});
    toast(d.message || "Saved.");
    openEntry(el.dataset.key); // shown afresh: a task's needs may be met now
  } catch (err) { lost(err); }
  finally { el.disabled = false; }
});
// showKeywords compares an entry's keywords with the others kept for it (from imports):
// use them instead, add those it lacks, or drop them (keywords.go).
async function showKeywords(key, box) {
  let d;
  try { d = await get("/api/keywords/" + encodeURIComponent(key), "json"); } catch (e) { lost(e); return; }
  const when = (t) => t ? new Date(t * 1000).toLocaleDateString() : "";
  const list = (ks, fresh) => ks.map((k) => fresh && fresh.includes(k) ? "<b>" + esc(k) + "</b>" : esc(k)).join(", ");
  box.innerHTML = '<div class="card absitem"><div class="line"><b>The entry\'s keywords</b></div><div style="font-size:13px">' + (d.current.length ? list(d.current) : '<span class="muted">none</span>') + "</div></div>" +
    d.others.map((k, i) => '<div class="card absitem"><div class="line"><b>Other ' + (i + 1) + '</b><span class="muted">' + esc(k.source || "unknown source") + (k.when ? ", " + esc(when(k.when)) : "") + "</span>" +
      '<span style="flex:1"></span><button class="action" data-kwdo="use" data-set="' + esc(k.set_key) + '" title="These instead of the entry\'s (which are kept among the others)">Use these</button>' +
      (k.new && k.new.length && d.current.length ? '<button class="plain" data-kwdo="add" data-set="' + esc(k.set_key) + '" title="Add those in bold to the entry\'s">Add the ' + k.new.length + " new</button>" : "") +
      '<button class="plain" data-kwdo="dismiss" data-set="' + esc(k.set_key) + '">Drop them</button></div><div style="font-size:13px">' + list(k.keywords, k.new) + "</div></div>").join("") +
    (d.others.length > 1 ? '<div class="line"><span style="flex:1"></span><button class="plain" data-kwdo="dismiss" data-set="all">Drop all the others</button></div>' : "") +
    '<div class="muted absmsg"></div>';
  box.hidden = false;
  for (const b of box.querySelectorAll("[data-kwdo]")) b.onclick = async () => {
    const say = (m) => { box.querySelector(".absmsg").textContent = m; };
    say("Working…");
    try {
      const r = await fetch(BASE + "/api/keywords/" + encodeURIComponent(key), { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action: b.dataset.kwdo, set_key: b.dataset.set }) });
      if (!r.ok) { say(await r.text()); return; }
      const res = await awaitSave(await r.json(), say);
      toast(res.message || "Done.");
      openEntry(key); // shown afresh
    } catch (e) { lost(e); say(String(e.message || e)); }
  };
}

// ---- pop-ups: an entry, an author; Back goes to the previous one ----
let stack = [];
function popup(title, html, push) {
  if (!push) stack = [];
  $("mtitle").textContent = title;
  $("mbody").innerHTML = html;
  showMergeState();
  $("mbody").scrollTop = 0;
  for (const a of $("mbody").querySelectorAll('a[href^="http"]')) { a.target = "_blank"; a.rel = "noopener"; }
  $("mback").style.visibility = stack.length > 1 ? "visible" : "hidden";
  placeOverlay();
  $("overlay").classList.add("open");
}
// placeOverlay starts a pop-up's overlay under the header (its height varies: the tabs
// wrap), so a pop-up sits below the tabs rather than under them (Erik, 2026-11-27).
function placeOverlay() { $("overlay").style.top = document.querySelector("header").getBoundingClientRect().bottom + "px"; }
window.addEventListener("resize", () => { if ($("overlay").classList.contains("open")) placeOverlay(); });
async function show(item) {
  try {
    const html = await get(item.kind === "entry" ? "/frag/entry/" + encodeURIComponent(item.id)
      : item.kind === "dblp" ? "/frag/dblp?key=" + encodeURIComponent(item.id) : "/frag/author/" + encodeURIComponent(item.id));
    popup(item.title, html, true);
    if (item.kind === "entry") showSelectTicks(item.id);
    else if (item.origin && item.origin.startsWith("sel-")) showListTicks(item.origin.slice(4));
  } catch (e) { lost(e); popup(item.title, '<p class="muted">' + esc(e.message || e) + "</p>", true); }
}

// In an author's pop-up opened from a Select tab: a tick before each entry, for
// that tab's selection.
async function showListTicks(selID) {
  const links = [...$("mbody").querySelectorAll("table.list tr[data-key]")];
  if (!links.length) return;
  let states;
  try { states = await get("/api/selstates?sel=" + selID + "&keys=" + encodeURIComponent(links.map((tr) => tr.dataset.key).join(",")), "json"); }
  catch (e) { return; }
  const view = views["sel-" + selID];
  const label = view ? document.querySelector('.tabs button[data-tab="sel-' + selID + '"]').dataset.label : "";
  const head = $("mbody").querySelectorAll(".card h2");
  if (head.length > 1 && label) head[1].insertAdjacentHTML("beforeend", ' <span class="muted">— ticks: Select: ' + esc(label) + "</span>");
  for (const tr of links) {
    const key = tr.dataset.key;
    tr.insertAdjacentHTML("afterbegin", '<td style="width:28px"><span class="selpick" data-sel="' + esc(selID) + '" data-key="' + esc(key) + '">' + SearchView.prototype.tickHTML(states[key] || 0) + "</span></td>");
    const pick = tr.firstElementChild.firstElementChild;
    pick.onclick = () => selPick(pick);
  }
}

// selPick turns a tick in a pop-up (as in the Select tab itself).
async function selPick(pick) {
  const view = views["sel-" + pick.dataset.sel];
  try {
    const r = await fetch(BASE + "/api/select/" + pick.dataset.sel + "/toggle", { method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ key: pick.dataset.key }) });
    if (!r.ok) throw new Error(await r.text());
    const d = await r.json();
    pick.querySelector(".tick").outerHTML = SearchView.prototype.tickHTML(d.state);
    if (view) { view.setInfo(d.info); view.setTick(pick.dataset.key, d.state); }
    if (d.error) alert(d.error);
  } catch (e) { lost(e); alert(e.message || e); }
}

// In an entry's pop-up: a tick per open Select tab, as in the tab itself.
async function showSelectTicks(key) {
  let states;
  try { states = await get("/api/selstate?key=" + encodeURIComponent(key), "json"); } catch (e) { return; }
  if (!states || !states.length || !$("overlay").classList.contains("open")) return;
  const labels = selectLabels(states);
  const line = document.createElement("div");
  line.className = "line";
  line.innerHTML = '<span class="label">Select</span>' + states.map((st, i) =>
    '<span class="selpick" data-sel="' + esc(st.id) + '" data-key="' + esc(st.key) + '">' + SearchView.prototype.tickHTML(st.state) + esc(labels[i]) + "</span>").join("");
  $("mbody").prepend(line); // above the citation
  for (const pick of line.querySelectorAll(".selpick")) pick.onclick = () => selPick(pick);
}
// A chain of pop-ups remembers the tab it was opened from (origin): from a Select
// tab, an author's entries can be ticked for that tab's selection.
function open1(kind, id, title) {
  const origin = stack.length ? stack[0].origin : current;
  const item = { kind, id, title, origin };
  stack.push(item);
  show(item);
}
function openEntry(key) { open1("entry", key, key); }
function closePopup() { stack = []; qOpen = false; delete tabPopups[current]; $("overlay").classList.remove("open"); }
$("mclose").onclick = closePopup;
// Enter in an entry's "add to a group" field adds it.
$("mbody").addEventListener("keydown", (e) => {
  if (e.key === "Enter" && (e.target.classList.contains("groupadd") || e.target.classList.contains("kwadd"))) { e.preventDefault(); const b = e.target.nextElementSibling; if (b) b.click(); }
});
// In a pop-up's list of entries (an author's), a click on a row opens the entry,
// but on its links and tick, and when it ends selecting text.
$("mbody").addEventListener("click", (e) => {
  const tr = e.target.closest("table.list tr[data-key]");
  if (!tr || e.target.closest("a, button, .selpick") || String(window.getSelection())) return;
  openEntry(tr.dataset.key);
});
// An author's list: the authored / edited ticks show the entries in a ticked role.
$("mbody").addEventListener("change", (e) => {
  if (!e.target.classList.contains("rolefilter")) return;
  const on = [...$("mbody").querySelectorAll(".rolefilter")].filter((b) => b.checked).map((b) => b.value);
  let n = 0;
  for (const tr of $("mbody").querySelectorAll("table.list tr[data-roles]")) {
    const show = tr.dataset.roles.split(" ").some((r) => on.includes(r));
    tr.hidden = !show;
    if (show) n++;
  }
  const count = $("mbody").querySelector(".rolecount");
  if (count) count.textContent = n;
});
// A PDF dropped on an entry's pop-up (anywhere on it, its title too), or on a row of
// an author's list.
$("overlay").addEventListener("dragover", (e) => {
  if (!draggingFiles(e) || !e.target.closest(".modal")) return;
  const top = stack[stack.length - 1];
  if (e.target.closest("table.list tr[data-key]") || (top && top.kind === "entry")) { e.preventDefault(); $("mbody").classList.add("dropping"); }
});
$("overlay").addEventListener("dragleave", (e) => { if (!$("overlay").contains(e.relatedTarget)) $("mbody").classList.remove("dropping"); });
$("overlay").addEventListener("drop", async (e) => {
  $("mbody").classList.remove("dropping");
  if (!draggingFiles(e)) return;
  const row = e.target.closest("table.list tr[data-key]"), top = stack[stack.length - 1];
  const key = row ? row.dataset.key : (top && top.kind === "entry" ? top.id : "");
  if (!key) return;
  e.preventDefault();
  if (await uploadPDF(key, e.dataTransfer.files[0])) show(top); // read the pop-up again: its PDF button
});
// A PDF dropped on an entry's edit tab (Erik, 2026-11-26).
document.addEventListener("dragover", (e) => {
  if (draggingFiles(e) && e.target.closest('section.panel[id^="panel-edit-"]')) e.preventDefault();
});
document.addEventListener("drop", async (e) => {
  const p = draggingFiles(e) && e.target.closest('section.panel[id^="panel-edit-"]');
  if (!p) return;
  e.preventDefault();
  const key = p.id.slice("panel-edit-".length);
  if (await uploadPDF(key, e.dataTransfer.files[0])) pdfChanged(key);
});
$("mback").onclick = () => { if (stack.length > 1) { stack.pop(); show(stack[stack.length - 1]); } };
$("overlay").addEventListener("mousedown", (e) => { if (e.target === $("overlay")) closePopup(); });
document.addEventListener("keydown", (e) => { if (e.key === "Escape" && $("overlay").classList.contains("open")) closePopup(); });

// ---- clicks inside fragments ----
// A DBLP key in a question: its record in the local store, shown under it (another pop-up
// would take the question's place); a second click hides it.
document.addEventListener("click", async (e) => {
  const a = e.target.closest("[data-dblpshow]");
  if (!a) return;
  e.preventDefault();
  const at = a.closest(".qbib"), next = at.nextElementSibling;
  if (next && next.classList.contains("dblpinline") && next.dataset.key === a.dataset.dblpshow) { next.remove(); return; }
  if (next && next.classList.contains("dblpinline")) next.remove();
  const box = document.createElement("div");
  box.className = "dblpinline"; box.dataset.key = a.dataset.dblpshow; box.textContent = "Reading the local DBLP store…";
  at.after(box);
  try { box.innerHTML = await get("/frag/dblp?key=" + encodeURIComponent(a.dataset.dblpshow)); } catch (err) { box.textContent = String(err.message || err); return; }
  for (const d of box.querySelectorAll("[data-dblp]")) { d.dataset.dblpshow = d.dataset.dblp; delete d.dataset.dblp; } // its crossref: here too
  for (const l of box.querySelectorAll('a[href^="http"]')) { l.target = "_blank"; l.rel = "noopener"; }
});
document.addEventListener("click", async (e) => {
  const el = e.target.closest("[data-pgin],[data-pgout],[data-groupin],[data-groupout],[data-entry],[data-dblp],[data-dblpadd],[data-author],[data-pdf],[data-getpdf],[data-pdfremove],[data-edit],[data-edit-abstract],[data-abstracts],[data-ai-abstract],[data-pdfsplit],[data-editauthor],[data-copy],[data-mark],[data-mergenow],[data-start],[data-pkey],[data-keywords],[data-kwfind],[data-ai-keywords],[data-kwout],[data-kwin],#stop");
  if (!el) return;
  e.preventDefault();
  if (el.dataset.editAbstract) { openEdit(el.dataset.editAbstract, true); return; }
  if (el.dataset.aiKeywords) {
    const llm = await chooseLLM(el);
    if (llm === null) return;
    el.disabled = true;
    try {
      const r = await fetch(BASE + "/api/ai/keywords/" + encodeURIComponent(el.dataset.aiKeywords) + "?how=" + el.dataset.how + "&agent=" + encodeURIComponent(llm), { method: "POST" });
      const text = r.ok ? (await r.json()).message : await r.text();
      toast(text); if (r.ok) el.textContent = "Asked: see the Dialogue tab soon"; else el.disabled = false;
    } catch (err) { lost(err); }
    return;
  }
  if (el.dataset.aiAbstract) {
    const llm = await chooseLLM(el);
    if (llm === null) return;
    el.disabled = true;
    try {
      const r = await fetch(BASE + "/api/ai/abstract/" + encodeURIComponent(el.dataset.aiAbstract) + "?agent=" + encodeURIComponent(llm), { method: "POST" });
      const text = r.ok ? (await r.json()).message : await r.text();
      toast(text); if (r.ok) el.textContent = "Asked: see the Dialogue tab soon"; else el.disabled = false;
    } catch (err) { lost(err); }
    return;
  }
  if (el.dataset.pdfsplit) {
    const llm = await chooseLLM(el, "No LLM: only what the page finder places");
    if (llm === null) return;
    el.disabled = true;
    try {
      const r = await fetch(BASE + "/api/pdfsplit/" + encodeURIComponent(el.dataset.pdfsplit) + "?agent=" + encodeURIComponent(llm), { method: "POST" });
      const text = r.ok ? (await r.json()).message : await r.text();
      toast(text); if (r.ok) el.textContent = "Splitting: see the Activity tab";
      else el.disabled = false;
    } catch (err) { lost(err); }
    return;
  }
  if (el.dataset.kwfind) { // keywords from elsewhere (keywords_lookup.go): kept as candidates
    const key = el.dataset.key, label = el.textContent;
    el.disabled = true; el.textContent = "Looking…";
    try {
      const r = await fetch(BASE + "/api/keywords/" + encodeURIComponent(key), { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action: "find", from: el.dataset.kwfind }) });
      if (!r.ok) { toast(await r.text()); return; }
      const d = await r.json();
      if (d.found === false) { toast(d.message); return; }
      const res = await awaitSave(d, toast);
      toast(res.message || "Done.");
      openEntry(key); // shown afresh, with the candidates to decide on
    } catch (err) { lost(err); }
    finally { el.disabled = false; el.textContent = label; }
    return;
  }
  if (el.dataset.keywords) { showKeywords(el.dataset.keywords, el.closest(".egrid").querySelector(".kwcmp")); return; }
  if (el.dataset.abstracts) { showAbstracts(el.dataset.abstracts, el.closest(".egrid").querySelector(".abscmp")); return; }
  if (el.dataset.start) { // an action on this entry or author
    if (el.dataset.confirm && !confirm(el.dataset.confirm)) return;
    startAction(el.dataset.start, el.dataset.given ? JSON.parse(el.dataset.given) : []);
    return;
  }
  if (el.dataset.pkey) { // a plugin's task on this entry (plugins.go)
    el.disabled = true;
    try {
      const r = await fetch(BASE + "/api/actions/plugin", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ plugin: el.dataset.plugin, task: el.dataset.task, key: el.dataset.pkey }) });
      if (!r.ok) { toast(await r.text()); el.disabled = false; return; }
      if (r.status === 202) { toast(el.dataset.task + ": started; see the Activity tab"); return; }
      const d = await awaitSave(await r.json(), () => {}); // a move between groups, done by the manager
      toast(d.message || (d.ok ? "Done." : "Not done."));
      if (d.ok) openEntry(el.dataset.pkey); else el.disabled = false; // shown afresh, in its new group
    } catch (err) { lost(err); el.disabled = false; }
    return;
  }
  if (el.dataset.mark) { markForMerge(el.dataset.mark, el.dataset.key); return; }
  if (el.dataset.mergenow) { closePopup(); openMerge(el.dataset.mergenow); return; }
  if (el.dataset.getpdf) { downloadPDF(el.dataset.getpdf); return; }
  if (el.dataset.copy) {
    try { await navigator.clipboard.writeText(el.dataset.copy); toast("Copied: " + el.dataset.copy); }
    catch (err) { prompt("Copy the key:", el.dataset.copy); }
    return;
  }
  // An entry's keywords (its pop-up), as its groups: a chip's × takes the keyword away, and
  // the chip stays, with + to put it back; the field and Add add keywords (keywords.go).
  if (el.dataset.kwout || el.dataset.kwin) {
    const chip = el.closest(".chip"), out = chip ? !chip.classList.contains("off") : false;
    const inp = chip ? null : el.parentElement.querySelector("input.kwadd");
    const key = chip ? el.dataset.key : el.dataset.kwin;
    const kw = chip ? el.dataset.kwout : (inp ? inp.value.trim() : "");
    if (!kw) { if (inp) inp.focus(); return; }
    el.disabled = true;
    try {
      const r = await fetch(BASE + "/api/keywords/" + encodeURIComponent(key), { method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ action: out ? "remove" : "addone", keyword: kw }) });
      if (!r.ok) throw new Error(await r.text());
      const d = await awaitSave(await r.json(), () => {});
      if (!d.ok) throw new Error(d.message || "not saved");
      toast(d.message || "Saved.");
      if (chip) {
        chip.classList.toggle("off", out);
        el.textContent = out ? "+" : "×";
        el.title = out ? "Put this keyword back" : "Take this keyword away (the chip stays: put it back with +)";
      } else openEntry(key); // shown afresh, with the new chips
    } catch (err) { toast(String(err.message || err)); }
    finally { el.disabled = false; }
    return;
  }
  // An entry's groups (its pop-up): a chip's × takes the entry out, and the chip stays,
  // unselected, with + to put it back (Erik, 2026-12-08); the field and Add put it in a
  // group, and the pop-up then shows the entry again. Saved as the Groups tab does.
  // A plugin's field shown as groups (Zotero's collections, v30.450), as the groups: × takes
  // the entry out (the chip stays, with + to put it back), the field and Add put it in one.
  if (el.dataset.pgin || el.dataset.pgout) {
    const chip = el.closest(".chip"), out = chip ? !chip.classList.contains("off") : false;
    const inp = chip ? null : el.parentElement.querySelector("input.pgadd");
    const key = chip ? el.dataset.key : el.dataset.pgin;
    const v = chip ? el.dataset.pgout : (inp ? inp.value.trim().replace(/,/g, ";") : "");
    if (!v) { if (inp) inp.focus(); return; }
    el.disabled = true;
    try {
      const r = await fetch(BASE + "/api/pluginfield/" + encodeURIComponent(key), { method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify(out ? { field: el.dataset.pgfield, remove: v } : { field: el.dataset.pgfield, add: v }) });
      if (!r.ok) throw new Error(await r.text());
      const d = await awaitSave(await r.json(), () => {});
      if (!d.ok) throw new Error(d.message || "not saved");
      toast(d.message || "Saved.");
      if (chip) {
        chip.classList.toggle("off", out);
        el.textContent = out ? "+" : "×";
        el.title = out ? "Put this entry back in " + v : "Take this entry out of " + v + " (the chip stays: put it back with +)";
        el.disabled = false;
      } else {
        const top = stack[stack.length - 1];
        if ($("overlay").classList.contains("open") && top) show(top);
      }
    } catch (err) { el.disabled = false; toast(String(err.message || err)); }
    return;
  }
  if (el.dataset.groupin || el.dataset.groupout) {
    const chip = el.closest(".chip"), out = chip ? !chip.classList.contains("off") : false;
    const inp = chip ? null : el.parentElement.querySelector("input.groupadd");
    const key = chip ? el.dataset.key : el.dataset.groupin;
    const g = chip ? el.dataset.groupout : (inp ? inp.value.trim() : "");
    if (!g) { if (inp) inp.focus(); return; }
    el.disabled = true;
    try {
      const r = await fetch(BASE + "/api/group/" + encodeURIComponent(g), { method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify(out ? { remove: [key] } : { add: [key] }) });
      if (!r.ok) throw new Error(await r.text());
      const d = await awaitSave(await r.json(), () => {});
      if (!d.ok) throw new Error(d.message || "not saved");
      toast(d.message || "Saved.");
      groupsChanged();
      if (chip) {
        chip.classList.toggle("off", out);
        el.textContent = out ? "+" : "×";
        el.title = out ? "Put this entry back in the group " + g : "Take this entry out of the group " + g + " (the chip stays: put it back with +)";
        el.disabled = false;
      } else {
        const top = stack[stack.length - 1];
        if ($("overlay").classList.contains("open") && top) show(top);
      }
    } catch (err) { el.disabled = false; toast(String(err.message || err)); }
    return;
  }
  if (el.dataset.pdfremove) {
    try {
      const r = await fetch(BASE + "/api/pdfremove/" + encodeURIComponent(el.dataset.pdfremove), { method: "POST" });
      if (!r.ok) { alert(await r.text()); return; }
      const d = await r.json();
      pdfChanged(el.dataset.pdfremove);
      toast(d.message, d.undo);
    } catch (err) { lost(err); }
    return;
  }
  if (el.dataset.dblpadd) { // in a DBLP record's pop-up
    el.disabled = true;
    const d = await addDblp(el.dataset.dblpadd);
    el.textContent = d && d.library_key ? "In the library: " + d.library_key : d ? "Adding: see the Activity tab" : "Add it";
    el.disabled = !!d;
    return;
  }
  if (el.dataset.dblp) { open1("dblp", el.dataset.dblp, "DBLP " + el.dataset.dblp); return; }
  if (el.dataset.editauthor) openEditAuthor(el.dataset.editauthor);
  else if (el.dataset.edit) openEdit(el.dataset.edit);
  else if (el.dataset.entry) openEntry(el.dataset.entry);
  else if (el.dataset.author) open1("author", el.dataset.author, el.dataset.name || el.dataset.author);
  else if (el.dataset.pdf && pdfInBrowser) { // pdf_viewer "browser", or no viewer where the service runs
    window.open(BASE + "/pdf/" + encodeURIComponent(el.dataset.pdf), "_blank", "noopener");
  } else if (el.dataset.pdf) {
    try { const r = await fetch(BASE + "/pdf/" + encodeURIComponent(el.dataset.pdf), { method: "POST" });
          const note = el.nextElementSibling;
          if (note && !el.classList.contains("rowpdf")) note.textContent = r.ok ? "Opened." : "Could not open it (" + r.status + ").";
          else if (!r.ok) alert("Could not open the PDF (" + r.status + ")."); } catch (err) { lost(err); }
  } else if (el.id === "stop") {
    if (!confirm("Stop the service for {{.Library}}? A running job is stopped first, and what is not pushed yet is pushed.")) return;
    try { await fetch(BASE + "/api/stop", { method: "POST" }); } catch (err) {}
    $("banner").style.display = "block";
    $("banner").textContent = "The service is stopping…";
    const wait = setInterval(async () => {
      try { await fetch(BASE + "/frag/status", { cache: "no-store" }); }
      catch (err) { clearInterval(wait); stopped = true; lost(err);
                    $("banner").textContent = "The service has stopped. Start it again with bib.manager -start, then open the UI with bib.manager -ui."; }
    }, 1000);
  }
});

(async () => {
await loadPrefs();
await setupTables();
await setupGroups();
mergeTray = Object.assign({ entries: [], authors: [] }, load("mergetray", {}));
mailTray = load("mailtray", []);
groupTray = new Set(load("grouptray", []));
showTray();
for (const b of $("tabs").querySelectorAll("button[data-tab]")) if (!linkedTab(b.dataset.tab)) b.draggable = true;
arrangeTabs();
layout = Object.assign(JSON.parse(JSON.stringify(defaultLayout)), load("layout", {}));
layout.widths = Object.assign({}, layout.widths);
joinVenue();
views.search = new SearchView($("panel-search"), null);
onShow.search = () => views.search.show();
await refreshSelects();
for (const n of load("edittabs", [])) { // the Edit and Contributor tabs open before a restart
  if (n.startsWith("edit-")) openEdit(n.slice(5)); else if (n.startsWith("author-")) openEditAuthor(n.slice(7));
}
// #<tab>, or #entry:<key> (the Search tab with that entry's pop-up);
// #<tab>/entry:<key> and #<tab>/author:<id>: that tab with the pop-up over it.
const deep = location.hash.match(/^#(?:([^/]*)\/)?(entry|author):(.+)$/);
if (deep) { showTab(deep[1] || "search"); const id = decodeURIComponent(deep[3]); open1(deep[2], id, id); }
else if (/^#merge-(entries|authors)(=|$)/.test(location.hash)) { openMergeFromHash(location.hash); }
else if (location.hash === "#mail-entries") { showTab("search"); openMail(); }
else if (location.hash.startsWith("#author-")) { const id = decodeURIComponent(location.hash.slice(8)); showTab("search"); openEditAuthor(id); }
else if (location.hash.startsWith("#edit-")) { const key = decodeURIComponent(location.hash.slice(6)); showTab("search"); openEdit(key); }
else showTab(location.hash.slice(1) || "search");
})();
</script>
</body>
</html>{{end}}

{{define "status"}}
<div class="cards">
  <div class="card">
    <h2>Service</h2>
    <div class="state">
      {{if .Busy}}<span class="dot busy"></span><div><b>Running</b><br><span class="muted">{{.Job}}<br>since {{.JobFrom}}</span></div>
      {{else}}<span class="dot ok"></span><div><b>Idle</b><br><span class="muted">no job running</span></div>{{end}}
    </div>
    <p class="muted">Version {{.Version}}, running since {{.Since}}.</p>
  </div>
  <div class="card">
    <h2>Shared DB copy</h2>
    <div class="state">
      {{if .Unpushed}}<span class="dot warn"></span><div><b>Changes not pushed yet</b><br>
        <span class="muted">{{if .PushDue}}push due at {{.PushDue}}{{else}}pushed by the next write job or -push{{end}}</span></div>
      {{else}}<span class="dot ok"></span><div><b>Up to date</b></div>{{end}}
    </div>
    {{if .Pushed}}<p class="muted">Last push: {{.Pushed}}.</p>{{end}}
  </div>
  <div class="card">
    <h2>AI sessions</h2>
    <p class="muted">How Claude and ChatGPT reach the library. It also works for chats that are open.</p>
    <p><label><input type="radio" name="aiway" value="lukani" data-access="sessions"{{if and .Access.Lukani (not .Access.Direct)}} checked{{end}}> <b>Through Lukani</b></label><br>
      <span class="muted">the usual way, with more control: for reading, for a paper's references, and to propose changes, entries, PDFs and e-mails{{if and .Access.Lukani .OnLukani}}; {{.OnLukani}}{{end}}</span></p>
    <p><label><input type="radio" name="aiway" value="direct" data-access="sessions"{{if and .Access.Direct (not .Access.Lukani)}} checked{{end}}> <b>Direct</b></label><br>
      <span class="muted">for emergencies: this app's own MCP server, with all tools</span></p>
    {{if and .Access.Direct .Access.Lukani}}<p class="pprob">Both are on now: choose one.</p>{{else if not (or .Access.Direct .Access.Lukani)}}<p class="pprob">Neither is on: AI sessions cannot reach the library. Choose one.</p>{{end}}
  </div>
  <div class="card">
    <h2>E-mail</h2>
    <p class="muted">How "Prepare e-mail" puts its drafts in your mailbox.</p>
    <p><label><input type="radio" name="mailway" value="on" data-access="mail"{{if .Access.MailThroughLukani}} checked{{end}}> <b>Through Lukani</b></label><br>
      <span class="muted">the usual way: by Lukani's e-mail service, with its own settings; directly when that is not running</span></p>
    <p><label><input type="radio" name="mailway" value="off" data-access="mail"{{if not .Access.MailThroughLukani}} checked{{end}}> <b>Direct</b></label><br>
      <span class="muted">for emergencies: from this app to the mail server of the setting mail_drafts</span></p>
  </div>
  <div class="card">
    <h2>Stop</h2>
    <p class="muted">Stops the service as <span class="key">-stop</span> does: a running job first, then what is not pushed yet is pushed.</p>
    <button class="action danger" id="stop">Stop the service</button>
  </div>
</div>
{{end}}

{{define "stats"}}
<table class="list statgrid"><colgroup><col><col class="n"><col class="b"></colgroup>{{range .Stats}}<tr><td>{{.Label}}</td><td class="num">{{.Value}}</td><td></td></tr>{{end}}</table>
<span id="hwsplit"></span>
<table class="list statgrid"><colgroup><col><col class="n"><col class="b"></colgroup>{{range .Homework}}<tr><td>{{.Label}}</td><td class="num">{{if .Known}}{{.Count}}{{else}}<span class="muted">—</span>{{end}}</td>
  <td>{{if gt .Count 0}}<button class="plain" data-start="{{.Action}}" title="Start it (in the Activity tab)">{{.Task}}</button>{{end}}</td></tr>{{end}}</table>
{{end}}

{{define "people"}}{{range $i, $p := .}}{{if $i}} and {{end}}<a href="#" data-author="{{$p.ID}}" data-name="{{tex $p.Name}}">{{$p.Name}}</a>{{end}}{{end}}
{{define "peopletext"}}{{range $i, $p := .}}{{if $i}}; {{end}}<a href="#" data-author="{{$p.ID}}" data-name="{{tex $p.Name}}">{{tex $p.Name}}</a>{{end}}{{end}}

{{define "entry"}}
<div class="card ref">{{if .Reference}}{{.Reference}}{{else}}<p class="muted">The reference (HTML) shows once the library is loaded or the running job is done (the busy light is then green); open the entry again then.</p>{{end}}
{{if .HasPDF}}<div class="refpdf"><button class="pdf" data-pdf="{{.Key}}" title="Open the PDF"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6"/><path d="M8 13h8M8 17h5"/></svg>Open the PDF</button><span class="muted"></span></div>{{else if .PDFSource}}<div class="refpdf"><span class="muted">No PDF yet</span><button class="plain" data-getpdf="{{.Key}}" title="Download it from {{.PDFSource}}">Download PDF</button></div>{{end}}</div>
{{if .SplitOpen}}<div class="line"><span class="label">Papers</span><span class="muted">{{.SplitOpen}} without a PDF of their own</span><button class="plain" data-pdfsplit="{{.Key}}" title="Cut the papers' PDFs from this PDF: a page finder places what it can, and those are cut at once; the LLM of your choice, if any, places the rest: its proposal comes to the Dialogue tab, and applying it cuts them">Split the PDF</button></div>{{end}}
{{if .Relations}}<div class="line"><span class="label">Versions</span><div>{{range .Relations}}<div style="margin:2px 0"><span class="muted">{{.Noun}}:</span> {{.Title}}{{if .Venue}}, <i>{{.Venue}}</i>{{end}}{{if .Year}}, {{.Year}}{{end}} <button class="plain" data-entry="{{.Key}}" title="Open {{.Key}}">Go there</button></div>{{end}}</div></div>{{end}}
<div class="card bib">
  <div>@{{.Type}}{<span class="key">{{.Key}}</span>,</div>
  <table>
    {{if .Authors}}<tr><td class="field">author</td><td class="eq">=</td><td>{{"{"}}{{template "people" .Authors}}{{"},"}}</td></tr>{{end}}
    {{if .Editors}}<tr><td class="field">editor</td><td class="eq">=</td><td>{{"{"}}{{template "people" .Editors}}{{"},"}}</td></tr>{{end}}
    {{range .Fields}}<tr><td class="field">{{.Name}}</td><td class="eq">=</td><td>{{"{"}}{{if .Entry}}<a href="#" data-entry="{{.Entry}}">{{.Value}}</a>{{else if .Dblp}}<a href="#" data-dblp="{{.Dblp}}" title="The record in the local DBLP store">{{.Value}}</a>{{else if .Link}}<a href="{{.Link}}" target="_blank" rel="noopener"{{if .Dead}} class="deadlink" title="{{.Dead}}"{{end}}>{{.Value}}</a>{{else if .Parts}}{{range $i, $p := .Parts}}{{if $i}}, {{end}}{{$p.Value}}{{range $p.Links}} <a href="{{.URL}}" target="_blank" rel="noopener" title="{{.URL}}">[{{.Label}}]</a>{{end}}{{end}}{{else}}{{.Value}}{{end}}{{"},"}}</td></tr>{{end}}
    {{if .GroupsField}}<tr><td class="field">groups</td><td class="eq">=</td><td>{{"{"}}{{.GroupsField}}{{"},"}}</td></tr>{{end}}
  </table>
  <div>}</div>
</div>
<div class="card"><div class="egrid">{{$k := .Key}}
<span class="label">Entry</span><div class="val"><button class="plain" data-edit="{{.Key}}" title="Edit this entry in an edit tab">Edit</button>
  <button class="plain" data-mark="entries" data-key="{{.Key}}" title="Collect it for a merge (the tray at the bottom)">Mark for merge</button>
  <button class="plain" data-mergenow="entries" disabled title="Compare and merge the marked entries (two or more)">Merge</button>
  <button class="plain" data-start="check_entry" data-given="{{given .Key}}" title="Run the checks on this entry (in the Activity tab)">Check</button>
  <span style="flex:1"></span>
  {{if .HasPDF}}<button class="plain" data-pdfremove="{{.Key}}" title="Move this PDF to the Trash (Undo for a few minutes)">Remove the PDF</button>{{end}}
  <button class="plain" data-start="delete_entry" data-given="{{given .Key}}" title="Delete this entry (asks first, in the Dialogue tab)">Delete</button></div>
<div class="sep"></div>
<span class="label">Groups</span><div class="val">{{range .Groups}}<span class="chip gchip">{{.}}<button class="chipx" data-groupout="{{.}}" data-key="{{$k}}" title="Take this entry out of the group {{.}} (the chip stays: put it back with +)">×</button></span>{{else}}<span class="muted">none</span>{{end}}</div>
<div class="val more"><input class="groupadd" list="entrygroups" placeholder="add to a group" autocomplete="off" style="width:220px"><button class="plain" data-groupin="{{.Key}}" title="Add this entry to the group typed (a new name makes a new group)">Add</button><datalist id="entrygroups">{{range .AllGroups}}<option value="{{.}}">{{end}}</datalist></div>
<div class="sep"></div>
<span class="label">Keywords</span><div class="val">{{range .Keywords}}<span class="chip gchip">{{.}}<button class="chipx" data-kwout="{{.}}" data-key="{{$k}}" title="Take this keyword away (the chip stays: put it back with +)">×</button></span>{{else}}<span class="muted">none</span>{{end}}</div>
<div class="val more"><span class="muted">From</span><button class="plain" data-kwfind="metadata" data-key="{{.Key}}" title="Read the keywords of the PDF's metadata, the DOI's metadata, and the DOI's landing page: what they have comes among the other keywords, to decide on">the metadata</button><button class="plain" data-kwfind="openalex" data-key="{{.Key}}" title="Read OpenAlex's keywords for the DOI (found by machine, not the authors'): they come among the other keywords, to decide on">OpenAlex</button><button class="plain" data-ai-keywords="{{.Key}}" data-how="pdf" title="Ask an LLM of your choice to read the keywords printed in the PDF (usually under the abstract) and propose them: they come to the Dialogue tab">the PDF, by an LLM</button><button class="plain" data-ai-keywords="{{.Key}}" data-how="suggest" title="Ask an LLM of your choice to suggest keywords from the abstract and the content: they come to the Dialogue tab">an LLM's suggestion</button>{{if .KeywordOthers}}<button class="action" data-keywords="{{.Key}}" title="Compare them with the entry's keywords: use them, add them, or drop them">Decide on {{.KeywordOthers}} other set{{if gt .KeywordOthers 1}}s{{end}}</button>{{end}}</div>
<div class="val more"><input class="kwadd" placeholder="add a keyword (or several, with commas)" autocomplete="off" style="width:280px"><button class="plain" data-kwin="{{.Key}}" title="Add the keywords typed (in lower case; acronyms and names with inner capitals kept)">Add</button></div>
<div class="val more kwcmp" hidden></div>
<div class="sep"></div>
<span class="label">Abstract</span><div class="val">{{if .HasAbstract}}<button class="plain" data-edit-abstract="{{.Key}}" title="Edit the abstract in an edit tab">Edit it</button>{{else}}<span class="muted">none</span><button class="plain" data-edit-abstract="{{.Key}}" title="Add an abstract in an edit tab">Add an abstract</button>{{end}}<button class="plain" data-ai-abstract="{{.Key}}" title="Ask an LLM of your choice to find the publication's abstract (its PDF, the DOI's page, …) and propose it: it comes to the Dialogue tab, nothing changes until you apply it">Ask an LLM to {{if .HasAbstract}}improve it{{else}}suggest one{{end}}</button>{{if .Others}}<button class="action" data-abstracts="{{.Key}}" title="Compare them with the entry's abstract: use one, or drop them">Decide on the {{.Others}} other abstract{{if gt .Others 1}}s{{end}}</button>{{end}}</div>
<div class="val more abscmp" hidden></div>
</div></div>
{{$pk := .Key}}{{range .Plugins}}<div class="card"><div class="egrid"><span class="label"><b>{{.Name}}</b></span><div class="val"></div>
{{range .Fields}}<span class="label" title="{{.Title}}">{{.Label}}</span><div class="val">{{if .Groups}}{{$f := .Name}}{{range .Chips}}<span class="chip gchip">{{.}}<button class="chipx" data-pgout="{{.}}" data-pgfield="{{$f}}" data-key="{{$pk}}" title="Take this entry out of {{.}} (the chip stays: put it back with +)">×</button></span>{{else}}<span class="muted">none</span>{{end}}</div>
<div class="val more"><input class="pgadd" list="pg-{{.Name}}" placeholder="add ({{.Label}})" autocomplete="off" style="width:280px"><button class="plain" data-pgin="{{$pk}}" data-pgfield="{{.Name}}" title="Add this entry to the one typed (a new name makes a new one)">Add</button><datalist id="pg-{{.Name}}">{{range .All}}<option value="{{.}}">{{end}}</datalist>{{else if .Values}}<select data-pfield="{{.Name}}" data-key="{{$pk}}"><option value="">{{if .Default}}(default: {{.Default}}){{else}}—{{end}}</option>{{$v := .Value}}{{range .Values}}<option{{if eq . $v}} selected{{end}}>{{.}}</option>{{end}}</select>{{else}}<input data-pfield="{{.Name}}" data-key="{{$pk}}" value="{{.Value}}" placeholder="{{if .Default}}{{.Default}}{{else}}none{{end}}" autocomplete="off" style="width:280px">{{end}}</div>
{{end}}<span class="label"></span><div class="val">{{range .Tasks}}<button class="action" data-plugin="{{.Plugin}}" data-task="{{.Label}}" data-pkey="{{$pk}}"{{if .Missing}} disabled{{end}} title="{{.Title}} ({{.Plugin}}; its run is in the Activity tab)">{{.Label}}</button>{{if .Missing}}<span class="muted">{{.Missing}}</span>{{end}}{{end}}</div>
</div></div>{{end}}
{{if or .Authors .Editors}}<details class="card" style="font-size:14px"><summary class="muted" style="cursor:pointer">One of the authors or editors is someone else</summary>
  <p class="muted" style="font-size:13px">Gives that position a contributor of its own, with the same name, recorded as a different person. For two people with the same name that neither an ORCID nor DBLP tells apart.</p>
  <table class="list">{{$key := .Key}}{{range .Authors}}<tr><td>{{tex .Name}}</td><td class="muted">author {{.Position}}</td><td class="key">{{.ID}}</td><td style="text-align:right"><button class="plain" data-start="split_position" data-given="{{given $key "author" .Position}}" data-confirm="Make this position ({{.Name}}) a different person?">Someone else</button></td></tr>{{end}}
  {{range .Editors}}<tr><td>{{tex .Name}}</td><td class="muted">editor {{.Position}}</td><td class="key">{{.ID}}</td><td style="text-align:right"><button class="plain" data-start="split_position" data-given="{{given $key "editor" .Position}}" data-confirm="Make this position ({{.Name}}) a different person?">Someone else</button></td></tr>{{end}}</table></details>{{end}}
{{end}}

{{define "edit"}}
<div class="editbar"><b>Editing</b> <span class="key">{{.Key}}</span>{{if .Alias}}<span class="muted">({{.Alias}})</span>{{end}}
  <button class="action edsave">Save</button><button class="plain edrevert">Revert</button><button class="plain edclose">Close</button>
  {{if .PDFSource}}<button class="plain" data-getpdf="{{.Key}}" title="No PDF yet: download it from {{.PDFSource}}">Download PDF</button>{{end}}
  <span class="edmsg"></span></div>
<div class="edstate" hidden data-state="{{.State}}"></div>
{{if .Reference}}<div class="card ref">{{.Reference}}</div>{{end}}
<div class="card">
  <table class="edit">
    <tr><td class="field">entry type</td><td><select class="edtype">{{range .Types}}<option{{if eq . $.Type}} selected{{end}}>{{.}}</option>{{end}}</select></td><td></td></tr>
    {{range .Fields}}<tr data-field="{{.Name}}" data-fit="{{.FitTypes}}"><td class="field" title="{{if .Required}}required for this type{{end}}">{{.Name}}{{if .Required}} *{{end}}</td>
      <td><textarea class="edval" rows="{{if eq .Name "abstract"}}8{{else if .Long}}2{{else}}1{{end}}">{{.Value}}</textarea>{{if .Output}}<div class="out">output: {{.Output}}</div>{{end}}</td>
      <td style="width:32px"><button class="plain edremove" title="Remove this field">×</button></td></tr>
    {{end}}
  </table>
  <div class="line" style="margin-top:10px"><select class="edadd" data-bytype="{{.AddableByType}}"><option value="">Add a field…</option>{{range .Addable}}<option>{{.}}</option>{{end}}</select>
    <button class="plain edabstract" title="Add or edit the abstract (LaTeX)">Abstract</button>
    <span class="muted">* required for the type. A changed field is shown in orange; Save runs bib.field for each.</span></div>
</div>
<div class="card"><h2>Groups</h2>
  <div class="edgroups" style="display:flex;gap:6px;flex-wrap:wrap;margin-bottom:8px">{{range .Groups}}<span class="groupchip" data-group="{{.}}">{{.}}<button title="Remove from this group">×</button></span>{{end}}</div>
  <div class="line"><select class="edgroupadd"><option value="">Add to a group…</option>{{range .AllGroups}}<option>{{.}}</option>{{end}}</select>
    <input class="edgroupnew" placeholder="or a new group" style="font-size:13px;padding:4px 8px;border:1px solid var(--border);border-radius:8px;background:var(--card);color:var(--text)"></div>
</div>
{{range .PluginGroups}}<div class="card edpcard" data-pgfield="{{.Name}}"><h2>{{.Plugin}}</h2>
  <div class="edpgroups" style="display:flex;gap:6px;flex-wrap:wrap;margin-bottom:8px">{{range .Values}}<span class="groupchip" data-group="{{.}}">{{.}}<button title="Take it out">×</button></span>{{end}}</div>
  <div class="line"><select class="edpgroupadd"><option value="">Add ({{.Label}})…</option>{{range .All}}<option>{{.}}</option>{{end}}</select>
    <input class="edpgroupnew" placeholder="or a new one" style="font-size:13px;padding:4px 8px;border:1px solid var(--border);border-radius:8px;background:var(--card);color:var(--text)"></div>
</div>{{end}}
{{end}}

{{define "editauthor"}}
<div class="editbar"><b>Editing contributor</b> <span class="key">{{.ID}}</span><span class="muted">({{.Entries}} entries)</span>
  <button class="action edsave">Save</button><button class="plain edrevert">Revert</button><button class="plain edclose">Close</button>
  <span class="edmsg"></span></div>
<div class="edstate" hidden data-name="{{.Name}}"></div>
<div class="card">
  <table class="edit">
    <tr><td class="field">name</td><td><textarea class="edname" rows="1">{{.Name}}</textarea>
      <div class="out">Changing it keeps the current name as another name form (an alias). A name that is another contributor's is refused: merge them instead (Mark for merge).</div></td></tr>
    <tr><td class="field">misspelt</td><td><div class="line" style="margin:0"><select class="edbad"><option value="{{.Name}}">{{.Name}}</option>{{range .Forms}}<option value="{{.}}">{{.}}</option>{{end}}</select>
      <input class="edgood" placeholder="the correct spelling" style="flex:1;font:13px ui-monospace, Menlo, monospace;padding:5px 8px;border:1px solid var(--border);border-radius:6px;background:var(--card);color:var(--text)"><button class="plain edcorrect">Correct everywhere</button></div>
      <div class="out">Replaces a wrong spelling in every entry; unlike a changed name, it is not kept as a name form. Asks first, in the Dialogue tab.</div></td></tr>
    <tr><td class="field">ORCID</td><td>{{range $i, $o := .ORCIDs}}{{if $i}}, {{end}}<a href="https://orcid.org/{{$o}}" target="_blank" rel="noopener">{{$o}}</a>{{else}}<span class="muted">none</span>{{end}}
      <textarea class="edorcid" rows="1" placeholder="add an ORCID: 0000-0000-0000-0000" style="margin-top:6px"></textarea></td></tr>
    <tr><td class="field">DBLP</td><td>{{if .DBLP}}<a href="https://dblp.org/pid/{{.DBLP}}.html" target="_blank" rel="noopener">{{.DBLP}}</a>{{else}}<span class="muted">none</span>{{end}}</td></tr>
    <tr><td class="field">name forms</td><td><div class="edforms" style="display:flex;gap:6px;flex-wrap:wrap;margin-bottom:6px">{{range .Forms}}<span class="groupchip" data-form="{{.}}">{{tex .}}<button title="Remove this name form">×</button></span>{{else}}<span class="muted">none</span>{{end}}</div>
      <div class="line" style="margin:0"><input class="edformnew" placeholder="add a name form, e.g. Dietz, J. L. G." style="flex:1;font:13px ui-monospace, Menlo, monospace;padding:5px 8px;border:1px solid var(--border);border-radius:6px;background:var(--card);color:var(--text)"><button class="plain edformadd">Add</button></div>
      <div class="out">A form found in an entry is taken as this contributor. Saved at once (not with Save).</div></td></tr>
  </table>
</div>
{{end}}

{{define "author"}}
<div class="line"><button class="plain" data-editauthor="{{.ID}}" title="Edit this contributor in an edit tab">Edit</button>
  <button class="plain" data-mark="authors" data-key="{{.ID}}" title="Collect them for a merge (the tray at the bottom)">Mark for merge</button>
  <button class="plain" data-mergenow="authors" disabled title="Compare and merge the marked contributors (two or more)">Merge</button></div>
<div class="card">
  <h2>{{tex .Name}} <span class="muted key">{{.ID}}</span></h2>
  <table class="list">
    <tr><td class="field">ORCID</td><td>{{range $i, $o := .ORCIDs}}{{if $i}}, {{end}}<a href="https://orcid.org/{{$o}}" target="_blank" rel="noopener">{{$o}}</a>{{else}}<span class="muted">none</span>{{end}}</td></tr>
    <tr><td class="field">DBLP</td><td>{{if .DBLP}}<a href="https://dblp.org/pid/{{.DBLP}}.html" target="_blank" rel="noopener">{{.DBLP}}</a>{{else}}<span class="muted">none</span>{{end}}</td></tr>
    <tr><td class="field">Other name forms</td><td>{{range $i, $f := .Forms}}{{if $i}}; {{end}}{{tex $f}}{{else}}<span class="muted">none</span>{{end}}</td></tr>
  </table>
</div>
<div class="card">
  <h2>Entries (<span class="rolecount">{{len .Results}}</span>)
    <label class="rolepick"><input type="checkbox" class="rolefilter" value="author" checked> authored ({{.Authored}})</label>
    <label class="rolepick"><input type="checkbox" class="rolefilter" value="editor" checked> edited ({{.Edited}})</label></h2>
  <table class="list">
    {{range .Results}}<tr data-key="{{.Key}}" data-roles="{{.Roles}}" title="{{.Key}}"><td class="year">{{.Year}}</td><td class="ref">{{if .HTML}}{{.HTML}}{{else}}{{if .Title}}{{tex .Title}}{{else}}<span class="key">{{.Key}}</span>{{end}}{{if .Authors}} — {{template "peopletext" .Authors}}{{end}}{{end}}</td>
      <td style="width:34px">{{if .HasPDF}}<button class="pdf rowpdf" data-pdf="{{.Key}}" title="Open the PDF"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6"/></svg></button>{{else if .Link}}<a class="fieldicon" href="{{.Link.URL}}" target="_blank" rel="noopener" title="{{.Link.Field}}: {{.Link.URL}}">{{if .Link.Image}}<img src="{{.Link.Image}}" width="14" height="14" alt="{{.Link.Field}}">{{else}}{{.Link.Icon}}{{end}}</a>{{end}}</td></tr>{{end}}
  </table>
</div>
{{end}}
`
