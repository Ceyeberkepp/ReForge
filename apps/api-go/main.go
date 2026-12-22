package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"
)

type App struct {
	db  *gorm.DB
	cfg Config
	log *slog.Logger
}

func main() {
	cfg := loadConfig()
	if len(os.Args)==2 && os.Args[1]=="--init-content" {
		if err:=initializeContentVolume(cfg.ContentRoot);err!=nil{panic(err)}
		return
	}
	db, err := openDB(cfg)
	if err != nil {
		panic(err)
	}
	if err := migrate(db); err != nil {
		panic(err)
	}

	app := &App{
		db:  db,
		cfg: cfg,
		log: slog.New(slog.NewJSONHandler(os.Stdout, novaLogHandlerOptions())),
	}
	if err := app.bootstrapAdmin(); err != nil {
		panic(err)
	}

	router := chi.NewRouter()
	router.Use(app.securityHeaders)
	router.Use(app.cors)

	router.Get("/health", app.health)
	router.Post("/api/auth/login", app.login)
	router.Post("/api/agents/enroll", app.enrollEndpoint)
	router.Post("/api/agents/check-in", app.endpointCheckIn)
	router.Get("/api/remote/deployments/{id}/image", app.remoteImageDownload)
	router.Head("/api/remote/deployments/{id}/image", app.remoteImageDownload)

	router.Get("/boot/ipxe", app.ipxe)
	router.Get("/boot/deploy.ipxe", app.deployIPXE)
	router.Get("/boot/register.ipxe", app.registerIPXE)
	router.Get("/boot/catalog.ipxe", app.pxeCatalog)
	router.Get("/boot/sources.ipxe", app.pxeSources)
	router.Get("/boot/action.ipxe", app.pxeAction)
	router.Get("/boot/assets/{kind}", app.getBrandingAsset)
	router.Post("/api/hosts/register", app.registerHost)

	router.Group(func(protected chi.Router) {
		protected.Use(app.auth)

		protected.Get("/api/auth/me", app.me)
		protected.Get("/api/auth/profile", app.getProfile)
		protected.Put("/api/auth/profile", app.saveProfile)
		protected.Get("/api/content-transfers", app.listPendingUploads)
		protected.Post("/api/content-transfers", app.startContentTransfer)
		protected.Get("/api/content-transfers/{id}", app.contentTransferStatus)
		protected.Get("/api/content-transfers/{id}/prefix", app.contentTransferPrefix)
		protected.Put("/api/content-transfers/{id}", app.appendContentTransfer)
		protected.Post("/api/content-transfers/{id}/finish", app.finishContentTransfer)
		protected.Delete("/api/content-transfers/{id}", app.cancelContentTransfer)
		protected.Post("/api/auth/logout", app.logout)
		protected.Post("/api/auth/password", app.changePassword)
		protected.Get("/api/auth/mfa", app.mfaStatus)
		protected.Post("/api/auth/mfa/enroll", app.mfaEnroll)
		protected.Post("/api/auth/mfa/confirm", app.mfaConfirm)
		protected.Post("/api/auth/mfa/disable", app.mfaDisable)

		protected.Get("/api/dashboard", app.withPermission("dashboard.read", app.dashboard))
		protected.Get("/api/installation/protection", app.withPermission("installation.manage", app.installationProtection))
		protected.Post("/api/installation/entitlement", app.withPermission("installation.manage", app.installEntitlement))

		protected.Get("/api/images", app.withPermission("images.read", app.listImages))
		protected.Post("/api/images", app.withPermission("images.write", app.saveImage))
		protected.Put("/api/images/{id}", app.withPermission("images.write", app.saveImage))
		protected.Delete("/api/images/{id}", app.withPermission("images.delete", app.deleteImage))
		protected.Post("/api/images/upload", app.withPermission("images.write", app.createContentUpload("gold")))
		protected.Post("/api/images/{id}/file", app.withPermission("images.write", app.uploadGoldImage))

		protected.Get("/api/departments", app.withPermission("departments.read", app.listDepartments))
		protected.Post("/api/departments", app.withPermission("departments.write", app.saveDepartment))
		protected.Put("/api/departments/{id}", app.withPermission("departments.write", app.saveDepartment))
		protected.Delete("/api/departments/{id}", app.withPermission("departments.delete", app.deleteDepartment))

		protected.Get("/api/software", app.withPermission("software.read", app.listSoftware))
		protected.Post("/api/software", app.withPermission("software.write", app.saveSoftware))
		protected.Put("/api/software/{id}", app.withPermission("software.write", app.saveSoftware))
		protected.Delete("/api/software/{id}", app.withPermission("software.delete", app.deleteSoftware))
		protected.Post("/api/software/bootstrap", app.withPermission("software.write", app.bootstrapSoftware))
		protected.Post("/api/software/upload", app.withPermission("software.write", app.createContentUpload("software")))
		protected.Post("/api/software/{id}/file", app.withPermission("software.write", app.uploadSoftware))

		protected.Get("/api/hosts", app.withPermission("hosts.read", app.listHosts))
		protected.Get("/api/agents", app.withPermission("hosts.read", app.listEndpointAgents))
		protected.Get("/api/agents/status", app.endpointAgentStatus)
		protected.Post("/api/hosts/{id}/agent-enrollment", app.issueEndpointEnrollment)
		protected.Delete("/api/hosts/{id}/agent", app.revokeEndpointAgent)
		protected.Post("/api/hosts", app.withPermission("hosts.write", app.saveHost))
		protected.Put("/api/hosts/{id}", app.withPermission("hosts.write", app.saveHost))
		protected.Delete("/api/hosts/{id}", app.withPermission("hosts.delete", app.deleteHost))

		protected.Get("/api/directory", app.withPermission("directory.read", app.getDirectory))
		protected.Put("/api/directory", app.withPermission("directory.write", app.saveDirectory))
		protected.Post("/api/directory/test", app.withPermission("directory.write", app.testDirectory))

		protected.Get("/api/deployments", app.withPermission("deployments.read", app.listDeployments))
		protected.Post("/api/deployments", app.withPermission("deployments.create", app.createDeployment))
		protected.Post("/api/deployments/batch", app.withPermission("deployments.create", app.createDeploymentBatch))
		protected.Post("/api/deployments/{id}/{action}", app.withPermission("deployments.control", app.deploymentAction))
		protected.Get("/api/deployments/{id}/plan", app.withPermission("deployments.read", app.deploymentPlan))
		protected.Get("/api/remote/status", app.remoteImageStatus)
		protected.Post("/api/remote/deployments/{id}/grant", app.issueRemoteImageGrant)
		protected.Delete("/api/remote/deployments/{id}/grant", app.revokeRemoteImageGrant)

		protected.Get("/api/pxe/tasks", app.withPermission("deployments.read", app.listPXETasks))
		protected.Post("/api/pxe/tasks/{id}/cancel", app.withPermission("deployments.control", app.cancelPXETask))
		protected.Get("/api/pxe", app.withPermission("pxe.settings.read", app.getPXE))
		protected.Put("/api/pxe", app.withPermission("pxe.settings.write", app.savePXE))
		protected.Post("/api/pxe/assets/{kind}", app.withPermission("admin.branding", app.uploadBrandingAsset))

		protected.Get("/api/admin/users", app.listAdminUsers)
		protected.Post("/api/admin/users", app.saveAdminUser)
		protected.Put("/api/admin/users/{id}", app.saveAdminUser)
		protected.Delete("/api/admin/users/{id}", app.deleteAdminUser)
		protected.Get("/api/admin/groups", app.listGroups)
		protected.Post("/api/admin/groups", app.saveGroup)
		protected.Put("/api/admin/groups/{id}", app.saveGroup)
		protected.Delete("/api/admin/groups/{id}", app.deleteGroup)

		protected.Get("/api/isos", app.withPermission("isos.read", app.listISOs))
		protected.Post("/api/isos", app.withPermission("isos.write", app.saveISO))
		protected.Put("/api/isos/{id}", app.withPermission("isos.write", app.saveISO))
		protected.Delete("/api/isos/{id}", app.withPermission("isos.delete", app.deleteISO))
		protected.Post("/api/isos/upload", app.withPermission("isos.write", app.createContentUpload("iso")))
		protected.Post("/api/isos/{id}/file", app.withPermission("isos.write", app.uploadISO))
		protected.Get("/api/drivers", app.withPermission("drivers.read", app.listDrivers))
		protected.Post("/api/drivers", app.withPermission("drivers.write", app.saveDriver))
		protected.Put("/api/drivers/{id}", app.withPermission("drivers.write", app.saveDriver))
		protected.Delete("/api/drivers/{id}", app.withPermission("drivers.delete", app.deleteDriver))
		protected.Post("/api/drivers/upload", app.withPermission("drivers.write", app.createContentUpload("driver")))
		protected.Post("/api/drivers/{id}/file", app.withPermission("drivers.write", app.uploadDriver))
		protected.Get("/api/clones", app.withPermission("clones.read", app.listClones))
		protected.Post("/api/clones", app.withPermission("clones.write", app.saveClone))
		protected.Put("/api/clones/{id}", app.withPermission("clones.write", app.saveClone))
		protected.Delete("/api/clones/{id}", app.withPermission("clones.delete", app.deleteClone))

		protected.Get("/api/audit", app.withPermission("audit.read", app.listAudit))
		protected.Get("/api/compliance", app.withPermission("compliance.read", app.complianceReport))
		protected.Put("/api/compliance/reviews/{id}", app.withPermission("compliance.review", app.saveComplianceReview))
	})

	router.Group(func(worker chi.Router) {
		worker.Use(app.workerAuth)
		worker.Get("/api/worker/jobs/next", app.workerNextJob)
		worker.Get("/api/worker/deployments/{id}/plan", app.deploymentPlan)
		worker.Get("/api/worker/deployments/{id}/image", app.workerImageDownload)
		worker.Head("/api/worker/deployments/{id}/image", app.workerImageDownload)
		worker.Patch("/api/worker/deployments/{id}", app.workerUpdate)
	})

	server := &http.Server{
		Addr:              cfg.Listen,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       0,
		WriteTimeout:      0,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	app.log.Info("ReForge API starting", "listen", cfg.Listen, "database", cfg.DBDriver)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		panic(err)
	}
}
