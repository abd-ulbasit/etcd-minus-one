// Package clusterverdict says "accepted" or "refused" about the runs of a whole cluster: one run
// folder, or the nine folders of a row. It asks the judges of each kind of file and holds their
// answers against what the variant must be. It is apart from package agree, which does the same for
// one API server, because a cluster run has other files, other questions and three steps of healing.
//
// It exists so that one place decides, and so that a table reads what was decided and no files. If it
// were wrong, a run that a rule should refuse would fill a row of the table.
//
// Every time is in microseconds since 1970, as in the files.
package clusterverdict
