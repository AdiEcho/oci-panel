package router

import (
	"net/http"
	"strings"

	"github.com/adiecho/oci-panel/internal/config"
	"github.com/adiecho/oci-panel/internal/controllers"
	"github.com/adiecho/oci-panel/internal/database"
	"github.com/adiecho/oci-panel/internal/middleware"
	"github.com/adiecho/oci-panel/internal/models"
	"github.com/adiecho/oci-panel/internal/services"
	"github.com/gin-gonic/gin"
)

type Services struct {
	Scheduler *services.SchedulerService
	Task      *services.TaskService
	Telegram  *services.TelegramService
}

func Setup(r *gin.Engine, cfg *config.Config) *Services {
	r.Use(middleware.RequestBodyLimitExcept(2<<20, "/api/oci/objectStorage/object/upload"))
	r.Use(middleware.CORS(cfg.Web.AllowOrigins))
	r.Use(middleware.AuthMiddleware())

	// 静态资源 - 前端构建文件
	r.Static("/assets", "./frontend/dist/assets")
	r.StaticFile("/favicon.ico", "./frontend/dist/favicon.ico")

	// 直接访问根路径返回前端页面
	r.GET("/", func(c *gin.Context) {
		c.File("./frontend/dist/index.html")
	})

	ociService := services.NewOCIService(cfg)
	instanceService := services.NewInstanceService(ociService)
	wsService := services.NewWebSocketService()
	schedulerService := services.NewSchedulerService(ociService)
	taskService := services.NewTaskService(database.GetDB(), ociService)
	telegramService := services.NewTelegramService(ociService)

	wsCtrl := controllers.NewWebSocketController(wsService, cfg.Web.AllowOrigins)
	r.GET("/ws/logs", wsCtrl.HandleWebSocket)

	api := r.Group("/api")
	{
		sysCtrl := controllers.NewSysController(cfg, schedulerService)
		sys := api.Group("/sys")
		{
			sys.POST("/login", sysCtrl.Login)
			sys.POST("/logout", sysCtrl.Logout)
			sys.POST("/checkMfaCode", sysCtrl.CheckMfaCode)
			sys.POST("/wsTicket", wsCtrl.IssueTicket)
			sys.GET("/getGlance", sysCtrl.GetGlance)
			sys.GET("/getSysCfg", sysCtrl.GetSysCfg)
			sys.POST("/updateCacheCfg", sysCtrl.UpdateCacheCfg)
			sys.POST("/refreshCache", sysCtrl.RefreshCache)
			sys.GET("/getAuthStatus", sysCtrl.GetAuthStatus)
			sys.POST("/generateMfaSecret", sysCtrl.GenerateMfaSecret)
			sys.POST("/enableMfa", sysCtrl.EnableMfa)
			sys.POST("/disableMfa", sysCtrl.DisableMfa)
		}

		passkeyCtrl := controllers.NewPasskeyController(cfg)
		passkey := api.Group("/passkey")
		{
			passkey.GET("/status", passkeyCtrl.GetStatus)
			passkey.POST("/beginRegistration", passkeyCtrl.BeginRegistration)
			passkey.POST("/finishRegistration", passkeyCtrl.FinishRegistration)
			passkey.POST("/beginLogin", passkeyCtrl.BeginLogin)
			passkey.POST("/finishLogin", passkeyCtrl.FinishLogin)
			passkey.POST("/disable", passkeyCtrl.Disable)
		}

		taskCtrl := controllers.NewTaskController(taskService)
		ociCtrl := controllers.NewOciController(ociService, schedulerService)
		oci := api.Group("/oci")
		{
			oci.POST("/userPage", ociCtrl.UserPage)
			oci.GET("/group/list", ociCtrl.ListConfigGroups)
			oci.POST("/group/create", ociCtrl.CreateConfigGroup)
			oci.POST("/group/update", ociCtrl.UpdateConfigGroup)
			oci.POST("/group/delete", ociCtrl.DeleteConfigGroup)
			oci.POST("/group/bind", ociCtrl.BatchBindConfigGroup)
			oci.POST("/addCfg", ociCtrl.AddCfg)
			oci.POST("/updateCfgName", ociCtrl.UpdateCfgName)
			oci.POST("/updateCfgEnabled", ociCtrl.UpdateCfgEnabled)
			oci.POST("/removeCfg", ociCtrl.RemoveCfg)
			oci.POST("/uploadKey", ociCtrl.UploadKey)
			oci.POST("/details", ociCtrl.GetConfigDetails)
			oci.POST("/details/instances", ociCtrl.GetConfigInstances)
			oci.POST("/details/volumes", ociCtrl.GetConfigVolumes)
			oci.POST("/details/vcns", ociCtrl.GetConfigVCNs)
			oci.POST("/nlb/list", ociCtrl.ListNlbPools)
			oci.POST("/nlb/create", ociCtrl.CreateNlbPool)
			oci.POST("/nlb/delete", ociCtrl.DeleteNlbPool)
			oci.POST("/nlb/reclaim", ociCtrl.ReclaimNlbPool)
			oci.POST("/tenant/info", ociCtrl.GetTenantInfo)
			oci.POST("/tenant/updatePwdEx", ociCtrl.UpdatePasswordExpiry)
			oci.POST("/tenant/updateUserInfo", ociCtrl.UpdateUserInfo)
			oci.POST("/tenant/deleteUser", ociCtrl.DeleteUser)
			oci.POST("/tenant/resetPassword", ociCtrl.ResetPassword)
			oci.POST("/tenant/deleteMfaDevice", ociCtrl.DeleteMfaDevice)
			oci.POST("/tenant/deleteApiKey", ociCtrl.DeleteApiKey)
			oci.POST("/traffic/data", ociCtrl.GetTrafficData)
			oci.GET("/traffic/condition", ociCtrl.GetTrafficCondition)
			oci.GET("/traffic/vnics", ociCtrl.GetInstanceVnics)
			oci.POST("/vcn/securityList", ociCtrl.GetSecurityList)
			oci.POST("/vcn/addSecurityRule", ociCtrl.AddSecurityRule)
			oci.POST("/vcn/releaseSecurityRules", ociCtrl.ReleaseSecurityRules)
			oci.POST("/vcn/delete", ociCtrl.DeleteVcn)
			oci.POST("/vcn/create", ociCtrl.CreateVcn)
			oci.POST("/images", ociCtrl.ListImages)
			oci.POST("/shapes", ociCtrl.ListShapes)

			// 引导卷备份
			oci.POST("/backup/list", ociCtrl.ListBootVolumeBackups)
			oci.POST("/backup/create", ociCtrl.CreateBootVolumeBackup)
			oci.POST("/backup/delete", ociCtrl.DeleteBootVolumeBackup)
			oci.POST("/backup/restore", ociCtrl.RestoreBootVolumeBackup)

			// 对象存储
			oci.POST("/objectStorage/buckets", ociCtrl.ListObjectStorageBuckets)
			oci.POST("/objectStorage/bucket/create", ociCtrl.CreateObjectStorageBucket)
			oci.POST("/objectStorage/bucket/delete", ociCtrl.DeleteObjectStorageBucket)
			oci.POST("/objectStorage/objects", ociCtrl.ListObjectStorageObjects)
			oci.POST("/objectStorage/object/upload", ociCtrl.UploadObjectStorageObject)
			oci.POST("/objectStorage/object/delete", ociCtrl.DeleteObjectStorageObject)
			oci.POST("/objectStorage/object/downloadUrl", ociCtrl.CreateObjectStorageDownloadURL)

			// MySQL HeatWave
			oci.POST("/mysql/systems", ociCtrl.ListMysqlDbSystems)
			oci.POST("/mysql/shapes", ociCtrl.ListMysqlShapes)
			oci.POST("/mysql/availabilityDomains", ociCtrl.ListMysqlAvailabilityDomains)
			oci.POST("/mysql/create", ociCtrl.CreateMysqlDbSystem)
			oci.POST("/mysql/action", ociCtrl.MysqlDbSystemAction)
			oci.POST("/mysql/delete", ociCtrl.DeleteMysqlDbSystem)
			oci.POST("/mysql/heatwave/add", ociCtrl.AddMysqlHeatWaveCluster)
			oci.POST("/mysql/heatwave/delete", ociCtrl.DeleteMysqlHeatWaveCluster)
			oci.POST("/mysql/heatwave/action", ociCtrl.MysqlHeatWaveAction)
		}

		instanceCtrl := controllers.NewInstanceController(instanceService, wsService)
		instance := api.Group("/instance")
		{
			instance.POST("/start", instanceCtrl.StartInstance)
			instance.POST("/stop", instanceCtrl.StopInstance)
			instance.POST("/reboot", instanceCtrl.RebootInstance)
			instance.POST("/terminate", instanceCtrl.TerminateInstance)
			instance.POST("/updateName", instanceCtrl.UpdateInstanceName)
			instance.POST("/changeIP", instanceCtrl.ChangePublicIP)
			instance.POST("/updateConfig", instanceCtrl.UpdateInstanceConfig)
			instance.POST("/updateBootVolume", instanceCtrl.UpdateBootVolume)
			instance.POST("/createCloudShell", instanceCtrl.CreateCloudShell)
			instance.POST("/attachIPv6", instanceCtrl.AttachIPv6)
			instance.POST("/autoRescue", instanceCtrl.AutoRescue)
			instance.POST("/enable500Mbps", instanceCtrl.Enable500Mbps)
			instance.POST("/disable500Mbps", instanceCtrl.Disable500Mbps)
			instance.POST("/bandwidth500/status", instanceCtrl.GetStatus500Mbps)
			instance.POST("/bandwidth500/plan", instanceCtrl.Plan500Mbps)
			instance.POST("/bandwidth500/migrate", instanceCtrl.Migrate500Mbps)
			instance.POST("/bandwidth500/reset", instanceCtrl.Reset500Mbps)
		}

		bootVolume := api.Group("/bootVolume")
		{
			bootVolume.POST("/update", instanceCtrl.UpdateBootVolumeById)
			bootVolume.POST("/delete", instanceCtrl.DeleteBootVolume)
		}

		keyCtrl := controllers.NewKeyController()
		key := api.Group("/key")
		{
			key.GET("/list", keyCtrl.ListKeys)
			key.POST("/create", keyCtrl.CreateKey)
			key.POST("/update", keyCtrl.UpdateKey)
			key.POST("/delete", keyCtrl.DeleteKey)
			key.GET("/standalone", keyCtrl.GetAllStandaloneKeys)
		}

		proxyCtrl := controllers.NewProxyController(ociService)
		proxy := api.Group("/proxy")
		{
			proxy.POST("/page", proxyCtrl.ProxyPage)
			proxy.GET("/list", proxyCtrl.ProxyList)
			proxy.POST("/create", proxyCtrl.CreateProxy)
			proxy.POST("/update", proxyCtrl.UpdateProxy)
			proxy.POST("/delete", proxyCtrl.DeleteProxy)
			proxy.POST("/test", proxyCtrl.TestProxy)
			proxy.POST("/batchTest", proxyCtrl.BatchTestProxy)
			proxy.POST("/batchBind", proxyCtrl.BatchBindProxy)
			proxy.POST("/import", proxyCtrl.ImportProxies)
		}

		task := api.Group("/task")
		{
			task.POST("/create", taskCtrl.CreateTask)
			task.POST("/list", taskCtrl.TaskList)
			task.POST("/start", taskCtrl.StartTask)
			task.POST("/stop", taskCtrl.StopTask)
			task.POST("/delete", taskCtrl.DeleteTask)
			task.POST("/batchDelete", taskCtrl.BatchDeleteTask)
			task.POST("/logs", taskCtrl.TaskLogs)
			task.POST("/clearLogs", taskCtrl.ClearTaskLogs)
		}

		presetCtrl := controllers.NewPresetController()
		preset := api.Group("/preset")
		{
			preset.POST("/create", presetCtrl.CreatePreset)
			preset.POST("/update", presetCtrl.UpdatePreset)
			preset.POST("/delete", presetCtrl.DeletePreset)
			preset.GET("/list", presetCtrl.ListPresets)
		}

		telegramCtrl := controllers.NewTelegramController(telegramService)
		telegram := api.Group("/telegram")
		{
			telegram.GET("/getConfig", telegramCtrl.GetConfig)
			telegram.POST("/updateConfig", telegramCtrl.UpdateConfig)
			telegram.POST("/testConnection", telegramCtrl.TestConnection)
			telegram.POST("/sendTestMessage", telegramCtrl.SendTestMessage)
			telegram.POST("/startBot", telegramCtrl.StartBot)
			telegram.POST("/stopBot", telegramCtrl.StopBot)
		}
	}

	// SPA fallback - 前端路由交还 index.html；/api 下未匹配的接口必须返回 JSON 404，
	// 否则 200 + HTML 会被前端 axios 当成成功响应。
	r.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api") {
			c.JSON(http.StatusNotFound, models.ErrorResponse(404, "接口不存在: "+c.Request.URL.Path))
			return
		}
		c.File("./frontend/dist/index.html")
	})

	return &Services{
		Scheduler: schedulerService,
		Task:      taskService,
		Telegram:  telegramService,
	}
}
