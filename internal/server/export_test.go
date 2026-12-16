package server

// NewHandler exposes newHandler to the external tests, which compare the registered patterns
// with openapi.json.
var NewHandler = newHandler
