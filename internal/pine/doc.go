// Package pine holds WATA's Pine scripts and the signal rules that run them, and says what an alert of a script becomes.
//
// Scripts and rules are files of the admin's Technical Analysis folder, which the admin writes and the TA engine reads:
//
//	scripts/<id>/script.json   a script: its name, its kind, its versions
//	scripts/<id>/v0001.pine    each of its versions, never written again
//	rules.json                 the signal rules
//	workspaces/<key>.json      the layout of a chart, kept as it comes
//	trash/<id>-<time>/         a script deleted, until it is removed by hand
//
// The Python services write and read the same ones: their bytes, their revisions and the words of a refusal are the
// contract.
//
// Package runner drives the program that runs a script, package replay runs a rule on recorded days.
package pine
