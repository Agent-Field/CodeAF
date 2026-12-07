// Package headless runs a headless Chrome or Chromium for a Factory step's
// proof: a screenshot of a page, or the frames per second a page draws. Every
// launch is bounded by a wall time and a memory limit, and its whole process
// group ends with it.
package headless
