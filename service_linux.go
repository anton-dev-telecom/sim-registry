package main

// service reports whether the process runs under a service manager. On Linux
// it always returns false, so main runs CLI commands or the HTTP server directly.
func service() bool { return false }
