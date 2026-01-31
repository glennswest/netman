package server

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"net/http"

	"github.com/gorilla/mux"
	log "github.com/sirupsen/logrus"

	"netman/models"
	"netman/scanner"
)

//go:embed web/*
var webFS embed.FS

type Server struct {
	port       int
	db         *models.DB
	scanner    *scanner.Scanner
	router     *mux.Router
	httpServer *http.Server
	version    string
}

func New(port int, db *models.DB, scanner *scanner.Scanner, version string) *Server {
	s := &Server{
		port:    port,
		db:      db,
		scanner: scanner,
		router:  mux.NewRouter(),
		version: version,
	}
	s.setupRoutes()
	return s
}

func (s *Server) setupRoutes() {
	// API routes
	api := s.router.PathPrefix("/api").Subrouter()
	api.HandleFunc("/version", s.handleVersion).Methods("GET")
	api.HandleFunc("/stats", s.handleStats).Methods("GET")
	api.HandleFunc("/hosts", s.handleListHosts).Methods("GET")
	api.HandleFunc("/hosts/{id}", s.handleGetHost).Methods("GET")
	api.HandleFunc("/hosts/{id}", s.handleDeleteHost).Methods("DELETE")
	api.HandleFunc("/networks", s.handleListNetworks).Methods("GET")
	api.HandleFunc("/networks/{cidr}", s.handleGetNetwork).Methods("GET")
	api.HandleFunc("/activities", s.handleListActivities).Methods("GET")
	api.HandleFunc("/logs", s.handleListLogs).Methods("GET")
	api.HandleFunc("/logs", s.handleClearLogs).Methods("DELETE")
	api.HandleFunc("/scan/dhcp", s.handleTriggerDHCPScan).Methods("POST")
	api.HandleFunc("/scan/ping", s.handleTriggerPingScan).Methods("POST")
	api.HandleFunc("/scan/dns", s.handleTriggerDNSScan).Methods("POST")
	api.HandleFunc("/scan/switch", s.handleTriggerSwitchScan).Methods("POST")
	api.HandleFunc("/scan/autoprovision", s.handleTriggerAutoProvision).Methods("POST")

	// Switch API routes
	api.HandleFunc("/switches", s.handleListSwitches).Methods("GET")
	api.HandleFunc("/switches/{name}/ports", s.handleGetSwitchPorts).Methods("GET")

	// Provisioning API routes
	api.HandleFunc("/provision/container", s.handleContainerIP).Methods("POST")
	api.HandleFunc("/provision/dns", s.handleDNSAdd).Methods("POST")
	api.HandleFunc("/provision/dns", s.handleDNSDelete).Methods("DELETE")
	api.HandleFunc("/provision/dhcp", s.handleDHCPAdd).Methods("POST")
	api.HandleFunc("/provision/dhcp", s.handleDHCPDelete).Methods("DELETE")

	// HTMX HTML fragment routes
	htmx := s.router.PathPrefix("/htmx").Subrouter()
	htmx.HandleFunc("/stats", s.handleStatsHTML).Methods("GET")
	htmx.HandleFunc("/hosts", s.handleHostsHTML).Methods("GET")
	htmx.HandleFunc("/hosts/{id}", s.handleHostDetailHTML).Methods("GET")
	htmx.HandleFunc("/networks", s.handleNetworksHTML).Methods("GET")
	htmx.HandleFunc("/networks-summary", s.handleNetworksSummaryHTML).Methods("GET")
	htmx.HandleFunc("/networks/hosts", s.handleNetworkHostsHTML).Methods("GET")
	htmx.HandleFunc("/activities", s.handleActivitiesHTML).Methods("GET")
	htmx.HandleFunc("/logs", s.handleLogsHTML).Methods("GET")
	htmx.HandleFunc("/switches", s.handleSwitchesHTML).Methods("GET")
	htmx.HandleFunc("/switches/{name}/ports", s.handleSwitchPortsHTML).Methods("GET")

	// Serve embedded web files
	webContent, _ := fs.Sub(webFS, "web")
	s.router.PathPrefix("/").Handler(http.FileServer(http.FS(webContent)))
}

func (s *Server) Run(ctx context.Context) error {
	s.httpServer = &http.Server{
		Addr:    fmt.Sprintf(":%d", s.port),
		Handler: s.router,
	}

	go func() {
		<-ctx.Done()
		s.httpServer.Shutdown(context.Background())
	}()

	log.Infof("Starting web server on port %d", s.port)
	err := s.httpServer.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}
