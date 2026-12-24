// Package automation defines the version 1 automation model, its single
// authoritative validator shared by the hub API, `regulus automation check`,
// and store tools (ECO-1, ARCH-6), and the database-backed store for
// automation drafts (#1167, #476).
//
// It does not execute triggers, conditions, or actions (that runtime is a
// separate issue, #1168).
package automation
