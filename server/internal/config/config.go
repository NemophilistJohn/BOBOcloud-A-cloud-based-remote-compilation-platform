package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"bobocloud-server/internal/auth"
	"bobocloud-server/internal/nodetoolchain"
)

const (
	minimumPackagePlanResultBytes       int64 = 4 << 10
	defaultPersonalCacheMaxGenerations        = 2
	maximumPersonalCacheMaxGenerations        = 32
	maximumRunOutputRetainedBytes             = 16 << 20
	minimumWSReadLimit                        = 4 << 10
	maximumWSReadLimit                        = 1 << 20
	maximumWSWriteWaitSeconds                 = 120
	maximumWSPingPeriodSeconds                = 300
	minimumChunkSize                          = 4 << 10
	maximumChunkSize                          = 1 << 20
	PersonalBuildResultReuseCompileOnly       = "compile-only"
	PersonalBuildResultReuseOff               = "off"
)

// UserConfig 是配置文件中预设用户的定义
type UserConfig struct {
	ID             string `json:"id"`              // 用户唯一标识
	Name           string `json:"name"`            // 显示名称
	APIKey         string `json:"api_key"`         // API Key（客户端填入 Authorization header）
	Role           string `json:"role"`            // root / admin / member（留空：id=admin→admin，其余→member）
	ContainerLimit int    `json:"container_limit"` // 容器配额
	RateLimit      int    `json:"rate_limit"`      // 请求速率限制（次/分钟）
	DiskQuotaMB    int    `json:"disk_quota_mb"`   // 磁盘配额（MB），0=不限
}

// RootUserConfig stores the initial root identity. Password remains a legacy
// decode field only; first-run credentials are set through the claim link.
type RootUserConfig struct {
	Username string `json:"username"` // 默认 "root"
	Email    string `json:"email"`
	Name     string `json:"name"`     // 显示名，默认 "Root Admin"
	Password string `json:"password"` // deprecated; retained to read older config files
}

// PackageSourceConfig is an administrator-controlled package source. CatalogURL
// supplies metadata from a trusted equivalent authority; InstallURL is the
// artifact endpoint selected by users. Request payloads can reference only ID.
type PackageSourceConfig struct {
	ID               string `json:"id"`
	Ecosystem        string `json:"ecosystem"`
	Name             string `json:"name"`
	Kind             string `json:"kind"`
	CatalogURL       string `json:"catalog_url"`
	InstallURL       string `json:"install_url"`
	EquivalenceGroup string `json:"equivalence_group"`
	Official         bool   `json:"official,omitempty"`
}

// Config 是服务端所有可配置项的集合。
type Config struct {
	// 网络配置
	ServerRoot string `json:"server_root"`
	HTTPPort   int    `json:"http_port"`
	WSPort     int    `json:"ws_port"`
	// DAPChildWSPort carries js-debug child sessions on a separate WebSocket
	// listener. It is never a Docker adapter port and must use the same TLS
	// policy as the primary API/WebSocket listeners.
	DAPChildWSPort int `json:"dap_child_ws_port"`
	// TLSRequired is a deployment guard. Development configurations may keep
	// TLS disabled, but a production unit can set this flag so an accidental
	// plaintext listener fails closed during configuration loading.
	TLSRequired           bool   `json:"tls_required"`
	TLSEnabled            bool   `json:"tls_enabled"`
	TLSCertFile           string `json:"tls_cert_file"`
	TLSKeyFile            string `json:"tls_key_file"`
	PublicHost            string `json:"public_host"`
	SyncSFTPPort          int    `json:"sync_sftp_port"`
	RootSSHCredentialFile string `json:"root_ssh_credential_file"`
	EnrollmentFile        string `json:"enrollment_file"`
	// Listener limits protect the public HTTP/WebSocket entry points without
	// imposing a write deadline on long-running compilation or streaming flows.
	HTTPReadHeaderTimeoutSeconds    int `json:"http_read_header_timeout_seconds"`
	HTTPRequestBodyTimeoutSeconds   int `json:"http_request_body_timeout_seconds"`
	HTTPIdleTimeoutSeconds          int `json:"http_idle_timeout_seconds"`
	HTTPMaxHeaderBytes              int `json:"http_max_header_bytes"`
	ShutdownGracePeriodSeconds      int `json:"shutdown_grace_period_seconds"`
	UserDeletionCleanupRetrySeconds int `json:"user_deletion_cleanup_retry_seconds"`

	// 数据目录
	DataDir string `json:"data_dir"`

	// Docker 池配置
	DockerHotPoolSize            int      `json:"docker_hot_pool_size"`
	DockerMaxConcurrentStarts    int      `json:"docker_max_concurrent_starts"`
	DockerMaxIdle                int      `json:"docker_max_idle"`
	DockerMemoryLimit            string   `json:"docker_memory_limit"`
	DockerCPULimit               string   `json:"docker_cpu_limit"`
	DockerTerminalTimeout        int      `json:"docker_terminal_timeout_seconds"`
	DockerPoolReplenishInterval  int      `json:"docker_pool_replenish_interval_seconds"`
	DockerDefaultNetwork         bool     `json:"docker_default_network"`
	DockerRegistryMirrors        []string `json:"docker_registry_mirrors"`         // 镜像加速器地址列表
	DockerPullTimeout            int      `json:"docker_pull_timeout_seconds"`     // 拉取超时（秒）
	DockerHardening              bool     `json:"docker_hardening"`                // 容器安全加固（cap-drop/no-new-privileges/pids-limit/init）
	DockerReadOnlyRootfs         bool     `json:"docker_readonly_rootfs"`          // 只读根文件系统（实验性，可能影响部分运行时）
	DockerContainerResetStrategy string   `json:"docker_container_reset_strategy"` // verified=确认无残留进程后仅清理工作区；restart=每次强制重启

	// 编译观测与有界结果保留。实时 WebSocket 输出不受结果保留上限影响。
	PerformanceMetricsEnabled  bool                     `json:"performance_metrics_enabled"`
	PerformanceMetricsWindow   int                      `json:"performance_metrics_window"`
	RunOutputRetainedBytes     int                      `json:"run_output_retained_bytes"`
	ArtifactMaxFiles           int                      `json:"artifact_max_files"`
	ArtifactMaxTotalBytes      int64                    `json:"artifact_max_total_bytes"`
	WorkspaceCopyMaxFiles      int                      `json:"workspace_copy_max_files"`
	WorkspaceCopyMaxTotalBytes int64                    `json:"workspace_copy_max_total_bytes"`
	WorkspaceCopyMaxPathBytes  int                      `json:"workspace_copy_max_path_bytes"`
	ResourceGovernance         ResourceGovernanceConfig `json:"resource_governance"`

	// Personal cache-v2 stores immutable dependency generations separately from
	// mutable incremental build state and reusable compile results.
	PersonalCacheMaxGenerations       int    `json:"personal_cache_max_generations"`
	PersonalBuildCacheEnabled         bool   `json:"personal_build_cache_enabled"`
	PersonalBuildResultReuse          string `json:"personal_build_result_reuse"`
	PersonalPersistReservationMB      int    `json:"personal_persist_reservation_mb"`
	PersonalPersistMaxFiles           int64  `json:"personal_persist_max_files"`
	PersonalPersistReservationFiles   int64  `json:"personal_persist_reservation_files"`
	PersonalPersistScanIntervalMS     int    `json:"personal_persist_scan_interval_ms"`
	PersonalPersistRetentionDays      int    `json:"personal_persist_retention_days"`
	PersonalPersistCleanupIntervalMin int    `json:"personal_persist_cleanup_interval_minutes"`

	// Dependency sources are configured server-side per ecosystem so untrusted
	// requests cannot turn a catalog or installer into an arbitrary URL fetcher.
	PackageCenterEnabled              bool              `json:"package_center_enabled"`
	PackageDefaultSource              string            `json:"package_default_source"`
	PackageDefaultSources             map[string]string `json:"package_default_sources,omitempty"`
	PackageCatalogTimeoutSeconds      int               `json:"package_catalog_timeout_seconds"`
	PackageCatalogMaxResponseBytes    int64             `json:"package_catalog_max_response_bytes"`
	PackageRuntimeProbeTimeoutSeconds int               `json:"package_runtime_probe_timeout_seconds"`
	PackageRuntimeMetadataTTLSeconds  int               `json:"package_runtime_metadata_ttl_seconds"`
	PackagePlanTTLSeconds             int               `json:"package_plan_ttl_seconds"`
	PackagePlanCompletedTTLSeconds    int               `json:"package_plan_completed_ttl_seconds"`
	PackageOperationTimeoutSeconds    int               `json:"package_operation_timeout_seconds"`
	// PackageNodeInstallScripts controls dependency package lifecycle scripts.
	// The isolated project-root package.json scripts are always removed.
	PackageNodeInstallScripts bool `json:"package_node_install_scripts"`
	// PackageNodePNPMVersion is an exact pnpm release shared by lockfile
	// resolution and dependency materialization. It is constrained to pnpm 9/10
	// while the managed runtime set includes both Node 20 and Node 22.
	PackageNodePNPMVersion          string                `json:"package_node_pnpm_version"`
	PackageOperationMaxPlans        int                   `json:"package_operation_max_plans"`
	PackageOperationMaxPlansPerUser int                   `json:"package_operation_max_plans_per_user"`
	PackagePlanStoreMaxBytes        int64                 `json:"package_plan_store_max_bytes"`
	PackagePlanStoreMaxBytesPerUser int64                 `json:"package_plan_store_max_bytes_per_user"`
	PackagePlanResultMaxBytes       int64                 `json:"package_plan_result_max_bytes"`
	PackageSources                  []PackageSourceConfig `json:"package_sources"`

	// 超时配置
	DefaultCompileTimeout      int `json:"compile_timeout_seconds"`
	RustCompileTimeout         int `json:"rust_compile_timeout_seconds"`
	DefaultRunTimeout          int `json:"run_timeout_seconds"`
	ExecutionMaxSessionSeconds int `json:"execution_max_session_seconds"`
	SessionTTL                 int `json:"session_ttl_seconds"`
	SessionCleanupInterval     int `json:"session_cleanup_interval_seconds"`

	// WebSocket 配置
	WSReadLimit  int `json:"ws_read_limit"`
	WSWriteWait  int `json:"ws_write_wait_seconds"`
	WSPingPeriod int `json:"ws_ping_period_seconds"`
	ChunkSize    int `json:"chunk_size"`

	// Interactive terminal sessions are independent WebSocket resources. Their
	// limits deliberately differ from short-lived run sessions so an abandoned
	// shell cannot retain a user container indefinitely.
	TerminalHandshakeTimeoutSeconds     int   `json:"terminal_handshake_timeout_seconds"`
	TerminalIdleTTLSeconds              int   `json:"terminal_idle_ttl_seconds"`
	TerminalMaxSessionSeconds           int   `json:"terminal_max_session_seconds"`
	TerminalMaxMessageBytes             int   `json:"terminal_max_message_bytes"`
	TerminalBandwidthPerMinuteBytes     int64 `json:"terminal_bandwidth_per_minute_bytes"`
	TerminalWorkspaceCopyTimeoutSeconds int   `json:"terminal_workspace_copy_timeout_seconds"`
	TerminalWorkspaceCopyMaxBytes       int64 `json:"terminal_workspace_copy_max_bytes"`

	// 认证配置
	AuthMode             string         `json:"auth_mode"`     // "single"=单机模式 / "multi"=多人模式（留空则按 auth_enabled 推断）
	AuthEnabled          bool           `json:"auth_enabled"`  // 向后兼容：等价于 auth_mode 的开关形式
	AdminAPIKey          string         `json:"admin_api_key"` // 向后兼容：auth_enabled=true 且 users 为空时生效
	Users                []UserConfig   `json:"users"`         // 预设用户列表（批量导入，API Key 用户）
	RootUser             RootUserConfig `json:"root_user"`     // 多人模式的 root 管理员种子
	DefaultQuota         int            `json:"default_quota"`
	DefaultRateLimit     int            `json:"default_rate_limit"`
	DefaultDiskQuotaMB   int            `json:"default_disk_quota_mb"`   // 新用户默认磁盘配额（MB），0=不限
	SessionTokenTTLHours int            `json:"session_token_ttl_hours"` // 登录会话 token 有效期（小时），默认 720（30 天）
	InviteTTLHours       int            `json:"invite_ttl_hours"`        // 邀请码默认有效期（小时），默认 168（7 天）
	LoginRateLimit       int            `json:"login_rate_limit"`        // 登录接口限速（次/分钟/IP），默认 5

	// 日志配置
	LogLevel  string `json:"log_level"`
	LogFormat string `json:"log_format"`

	// BoltDB 路径
	DBPath string `json:"db_path"`

	// 运行历史
	HistoryMaxPerUser int `json:"history_max_per_user"` // 每用户保留的最大运行历史条数（listRunHistory 的返回上限 + 清理阈值）

	// 团队增量编译缓存。配额按团队统计，后台只淘汰不活跃的 LRU 命名空间。
	TeamCacheDefaultQuotaMB     int `json:"team_cache_default_quota_mb"`
	TeamCacheCleanupIntervalMin int `json:"team_cache_cleanup_interval_minutes"`
	// Shared immutable project-offer archives; independent from personal/team caches.
	ProjectSnapshotCapacityBytes int64 `json:"project_snapshot_capacity_bytes"`
	ProjectSnapshotReserveBytes  int64 `json:"project_snapshot_reserve_bytes"`

	// Remote language servers and their independent analysis cache. LSP cache
	// never shares a root with team incremental build/dependency caches.
	LSPEnabled                 bool   `json:"lsp_enabled"`
	LSPManifestPath            string `json:"lsp_manifest_path"`
	LSPMaxSessions             int    `json:"lsp_max_sessions"`
	LSPMaxSessionsPerUser      int    `json:"lsp_max_sessions_per_user"`
	LSPIdleTTLSeconds          int    `json:"lsp_idle_ttl_seconds"`
	LSPMaxMessageBytes         int    `json:"lsp_max_message_bytes"`
	LSPBandwidthPerMinuteBytes int64  `json:"lsp_bandwidth_per_minute_bytes"`
	LSPCacheQuotaMB            int    `json:"lsp_cache_quota_mb"`
	LSPCacheRetentionDays      int    `json:"lsp_cache_retention_days"`
	LSPMemoryLimit             string `json:"lsp_memory_limit"`
	LSPCPULimit                string `json:"lsp_cpu_limit"`

	// Remote debug adapters are independent from LSP analyzers. Every DAP
	// session owns one managed Docker adapter/debuggee container.
	DAPEnabled                     bool   `json:"dap_enabled"`
	DAPManifestPath                string `json:"dap_manifest_path"`
	DAPMaxSessions                 int    `json:"dap_max_sessions"`
	DAPMaxSessionsPerUser          int    `json:"dap_max_sessions_per_user"`
	DAPIdleTTLSeconds              int    `json:"dap_idle_ttl_seconds"`
	DAPMaxSessionSeconds           int    `json:"dap_max_session_seconds"`
	DAPHandshakeTimeoutSeconds     int    `json:"dap_handshake_timeout_seconds"`
	DAPMaxMessageBytes             int    `json:"dap_max_message_bytes"`
	DAPBandwidthPerMinuteBytes     int64  `json:"dap_bandwidth_per_minute_bytes"`
	DAPMemoryLimit                 string `json:"dap_memory_limit"`
	DAPCPULimit                    string `json:"dap_cpu_limit"`
	DAPNetworkEnabled              bool   `json:"dap_network_enabled"`
	DAPWorkspaceCopyTimeoutSeconds int    `json:"dap_workspace_copy_timeout_seconds"`
	DAPWorkspaceCopyMaxBytes       int64  `json:"dap_workspace_copy_max_bytes"`
}

// Default 返回带默认值的配置。
func Default() *Config {
	return &Config{
		ServerRoot:                      "/shareOnling",
		HTTPPort:                        3100,
		SyncSFTPPort:                    3103,
		WSPort:                          3101,
		DAPChildWSPort:                  3102,
		TLSRequired:                     false,
		TLSEnabled:                      false,
		HTTPReadHeaderTimeoutSeconds:    10,
		HTTPRequestBodyTimeoutSeconds:   15,
		HTTPIdleTimeoutSeconds:          90,
		HTTPMaxHeaderBytes:              1 << 20,
		ShutdownGracePeriodSeconds:      15,
		UserDeletionCleanupRetrySeconds: 15,
		DataDir:                         "./data",
		DockerHotPoolSize:               2,
		DockerMaxConcurrentStarts:       4,
		DockerMaxIdle:                   5,
		DockerMemoryLimit:               "512m",
		DockerCPULimit:                  "1.0",
		DockerTerminalTimeout:           300,
		DockerPoolReplenishInterval:     10,
		DockerDefaultNetwork:            true,
		DockerRegistryMirrors: []string{
			"https://docker.m.daocloud.io",
		},
		DockerPullTimeout:                 600,
		DockerHardening:                   true,
		DockerReadOnlyRootfs:              false,
		DockerContainerResetStrategy:      "verified",
		PerformanceMetricsEnabled:         true,
		PerformanceMetricsWindow:          512,
		RunOutputRetainedBytes:            256 << 10,
		ArtifactMaxFiles:                  128,
		ArtifactMaxTotalBytes:             64 << 20,
		WorkspaceCopyMaxFiles:             20_000,
		WorkspaceCopyMaxTotalBytes:        1 << 30,
		WorkspaceCopyMaxPathBytes:         4096,
		ResourceGovernance:                DefaultResourceGovernance(),
		PersonalCacheMaxGenerations:       defaultPersonalCacheMaxGenerations,
		PersonalBuildCacheEnabled:         true,
		PersonalBuildResultReuse:          PersonalBuildResultReuseCompileOnly,
		PersonalPersistReservationMB:      256,
		PersonalPersistMaxFiles:           250_000,
		PersonalPersistReservationFiles:   10_000,
		PersonalPersistScanIntervalMS:     250,
		PersonalPersistRetentionDays:      30,
		PersonalPersistCleanupIntervalMin: 10,
		PackageCenterEnabled:              true,
		PackageDefaultSource:              "pypi-official",
		PackageDefaultSources:             map[string]string{"python": "pypi-official", "node": "npm-official"},
		PackageCatalogTimeoutSeconds:      8,
		PackageCatalogMaxResponseBytes:    4 << 20,
		PackageRuntimeProbeTimeoutSeconds: 3,
		PackageRuntimeMetadataTTLSeconds:  60 * 60,
		PackagePlanTTLSeconds:             15 * 60,
		PackagePlanCompletedTTLSeconds:    60 * 60,
		PackageOperationTimeoutSeconds:    10 * 60,
		PackageNodeInstallScripts:         true,
		PackageNodePNPMVersion:            nodetoolchain.DefaultPNPMVersion,
		PackageOperationMaxPlans:          512,
		PackageOperationMaxPlansPerUser:   32,
		PackagePlanStoreMaxBytes:          64 << 20,
		PackagePlanStoreMaxBytesPerUser:   16 << 20,
		PackagePlanResultMaxBytes:         64 << 10,
		PackageSources: []PackageSourceConfig{
			{ID: "pypi-official", Ecosystem: "python", Name: "PyPI", Kind: "official", CatalogURL: "https://pypi.org", InstallURL: "https://pypi.org/simple/", EquivalenceGroup: "pypi", Official: true},
			{ID: "pypi-tuna", Ecosystem: "python", Name: "TUNA", Kind: "mirror", CatalogURL: "https://pypi.tuna.tsinghua.edu.cn", InstallURL: "https://pypi.tuna.tsinghua.edu.cn/simple/", EquivalenceGroup: "pypi"},
			{ID: "pypi-aliyun", Ecosystem: "python", Name: "Aliyun", Kind: "mirror", CatalogURL: "https://pypi.org", InstallURL: "https://mirrors.aliyun.com/pypi/simple/", EquivalenceGroup: "pypi"},
			{ID: "npm-official", Ecosystem: "node", Name: "npm", Kind: "official", CatalogURL: "https://registry.npmjs.org", InstallURL: "https://registry.npmjs.org/", EquivalenceGroup: "npm", Official: true},
			{ID: "npm-npmmirror", Ecosystem: "node", Name: "npmmirror", Kind: "mirror", CatalogURL: "https://registry.npmmirror.com", InstallURL: "https://registry.npmmirror.com/", EquivalenceGroup: "npm"},
		},
		DefaultCompileTimeout:               30,
		RustCompileTimeout:                  60,
		DefaultRunTimeout:                   30,
		ExecutionMaxSessionSeconds:          600,
		SessionTTL:                          120,
		SessionCleanupInterval:              30,
		WSReadLimit:                         65536,
		WSWriteWait:                         10,
		WSPingPeriod:                        30,
		ChunkSize:                           200000,
		TerminalHandshakeTimeoutSeconds:     10,
		TerminalIdleTTLSeconds:              900,
		TerminalMaxSessionSeconds:           3600,
		TerminalMaxMessageBytes:             65536,
		TerminalBandwidthPerMinuteBytes:     8 << 20,
		TerminalWorkspaceCopyTimeoutSeconds: 30,
		TerminalWorkspaceCopyMaxBytes:       512 << 20,
		AuthMode:                            "", // 留空按 auth_enabled 推断
		AuthEnabled:                         false,
		Users:                               nil, // 预设用户列表，留空则使用 admin_api_key 创建单用户
		RootUser:                            RootUserConfig{Username: "root", Name: "Root Admin"},
		DefaultQuota:                        5,
		DefaultRateLimit:                    60,
		DefaultDiskQuotaMB:                  2048, // 2GB
		SessionTokenTTLHours:                720,  // 30 天
		InviteTTLHours:                      168,  // 7 天
		LoginRateLimit:                      5,
		LogLevel:                            "info",
		LogFormat:                           "json",
		DBPath:                              "",
		HistoryMaxPerUser:                   200,
		TeamCacheDefaultQuotaMB:             4096,
		TeamCacheCleanupIntervalMin:         10,
		ProjectSnapshotCapacityBytes:        2 << 30,
		ProjectSnapshotReserveBytes:         1 << 30,
		LSPEnabled:                          true,
		LSPManifestPath:                     "lsp_servers.json",
		LSPMaxSessions:                      8,
		LSPMaxSessionsPerUser:               2,
		LSPIdleTTLSeconds:                   900,
		LSPMaxMessageBytes:                  1 << 20,
		LSPBandwidthPerMinuteBytes:          16 << 20,
		LSPCacheQuotaMB:                     1024,
		LSPCacheRetentionDays:               7,
		LSPMemoryLimit:                      "512m",
		LSPCPULimit:                         "1.0",
		DAPEnabled:                          true,
		DAPManifestPath:                     "dap_adapters.json",
		DAPMaxSessions:                      1,
		DAPMaxSessionsPerUser:               1,
		DAPIdleTTLSeconds:                   900,
		DAPMaxSessionSeconds:                3600,
		DAPHandshakeTimeoutSeconds:          10,
		DAPMaxMessageBytes:                  1 << 20,
		DAPBandwidthPerMinuteBytes:          16 << 20,
		DAPMemoryLimit:                      "384m",
		DAPCPULimit:                         "1.0",
		DAPNetworkEnabled:                   false,
		DAPWorkspaceCopyTimeoutSeconds:      30,
		DAPWorkspaceCopyMaxBytes:            512 << 20,
	}
}

// IsMultiUser 返回是否为多人模式：auth_mode 显式指定优先，否则按 auth_enabled 推断
func (c *Config) IsMultiUser() bool {
	switch c.AuthMode {
	case "multi":
		return true
	case "single":
		return false
	default:
		return c.AuthEnabled
	}
}

// SessionTokenTTL 返回登录会话有效期
func (c *Config) SessionTokenTTL() time.Duration {
	if c.SessionTokenTTLHours <= 0 {
		return 720 * time.Hour
	}
	return time.Duration(c.SessionTokenTTLHours) * time.Hour
}

// InviteTTL 返回邀请码默认有效期
func (c *Config) InviteTTL() time.Duration {
	if c.InviteTTLHours <= 0 {
		return 168 * time.Hour
	}
	return time.Duration(c.InviteTTLHours) * time.Hour
}

// Load 从 JSON 文件加载配置，并应用环境变量覆盖。
// 如果文件不存在，则返回默认配置。
func Load(path string) (*Config, error) {
	cfg := Default()

	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			if !os.IsNotExist(err) {
				return nil, fmt.Errorf("failed to read config file %s: %w", path, err)
			}
		} else {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(data, &fields); err != nil {
				return nil, fmt.Errorf("failed to parse config file %s: %w", path, err)
			}
			if _, retired := fields["personal_dependency_scope"]; retired {
				return nil, fmt.Errorf("personal_dependency_scope was removed with cache-v2; remove the retired field")
			}
			// Ignore retired total-container and pool-waiting policy; resource admission now owns
			// capacity and this setting must not constrain concurrent Docker starts.
			delete(fields, "docker_max_containers")
			delete(fields, "docker_queue_size")
			delete(fields, "docker_queue_timeout_seconds")
			data, err = json.Marshal(fields)
			if err != nil {
				return nil, fmt.Errorf("failed to normalize config file %s: %w", path, err)
			}
			strictData, err := stripDocumentationFields(data)
			if err != nil {
				return nil, fmt.Errorf("failed to normalize config file %s: %w", path, err)
			}
			decoder := json.NewDecoder(bytes.NewReader(strictData))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(cfg); err != nil {
				return nil, fmt.Errorf("failed to parse config file %s: %w", path, err)
			}
			if _, configured := fields["package_default_sources"]; !configured {
				// A legacy config may replace package_sources without knowing about
				// per-ecosystem defaults. Rebuild the map from that source set below.
				cfg.PackageDefaultSources = nil
			}
		}
	}

	if err := applyPersonalCacheV2EnvOverrides(cfg); err != nil {
		return nil, err
	}
	if err := applyProjectSnapshotOverrides(cfg); err != nil {
		return nil, err
	}

	// 环境变量覆盖
	applyEnvOverrides(cfg)
	if err := normalizeUserIdentities(cfg); err != nil {
		return nil, err
	}

	// 推导 DBPath（如果未显式设置）
	if cfg.DBPath == "" {
		cfg.DBPath = cfg.DataDir + "/db/bobocloud.db"
	}

	// 历史条数兜底（旧配置文件无此字段或显式置 0 时用默认值）
	if cfg.HistoryMaxPerUser <= 0 {
		cfg.HistoryMaxPerUser = 200
	}
	if cfg.TeamCacheDefaultQuotaMB <= 0 {
		cfg.TeamCacheDefaultQuotaMB = 4096
	}
	if cfg.TeamCacheCleanupIntervalMin <= 0 {
		cfg.TeamCacheCleanupIntervalMin = 10
	}
	if cfg.DockerMaxConcurrentStarts <= 0 {
		return nil, fmt.Errorf("docker_max_concurrent_starts must be greater than zero")
	}

	if cfg.DockerPoolReplenishInterval <= 0 {
		return nil, fmt.Errorf("docker_pool_replenish_interval_seconds must be greater than zero")
	}
	if cfg.HTTPReadHeaderTimeoutSeconds <= 0 {
		cfg.HTTPReadHeaderTimeoutSeconds = 10
	}
	if cfg.HTTPRequestBodyTimeoutSeconds <= 0 {
		cfg.HTTPRequestBodyTimeoutSeconds = 15
	} else if cfg.HTTPRequestBodyTimeoutSeconds > 300 {
		return nil, fmt.Errorf("http_request_body_timeout_seconds must not exceed 300")
	}
	if cfg.HTTPIdleTimeoutSeconds <= 0 {
		cfg.HTTPIdleTimeoutSeconds = 90
	}
	if cfg.HTTPMaxHeaderBytes <= 0 {
		cfg.HTTPMaxHeaderBytes = 1 << 20
	}
	if cfg.ShutdownGracePeriodSeconds <= 0 {
		cfg.ShutdownGracePeriodSeconds = 15
	}
	if cfg.UserDeletionCleanupRetrySeconds <= 0 {
		cfg.UserDeletionCleanupRetrySeconds = 15
	}
	if cfg.ExecutionMaxSessionSeconds <= 0 {
		cfg.ExecutionMaxSessionSeconds = 600
	} else if cfg.ExecutionMaxSessionSeconds > 24*60*60 {
		return nil, fmt.Errorf("execution_max_session_seconds must not exceed 86400")
	}
	cfg.DockerContainerResetStrategy = strings.ToLower(strings.TrimSpace(cfg.DockerContainerResetStrategy))
	if cfg.DockerContainerResetStrategy == "" {
		cfg.DockerContainerResetStrategy = "verified"
	}
	if cfg.DockerContainerResetStrategy != "verified" && cfg.DockerContainerResetStrategy != "restart" {
		return nil, fmt.Errorf("docker_container_reset_strategy must be verified or restart")
	}
	if cfg.PerformanceMetricsWindow <= 0 {
		cfg.PerformanceMetricsWindow = 512
	}
	if err := normalizeResourceGovernance(&cfg.ResourceGovernance); err != nil {
		return nil, err
	}
	if cfg.RunOutputRetainedBytes <= 0 {
		cfg.RunOutputRetainedBytes = 256 << 10
	} else if cfg.RunOutputRetainedBytes > maximumRunOutputRetainedBytes {
		return nil, fmt.Errorf("run_output_retained_bytes must not exceed %d", maximumRunOutputRetainedBytes)
	}
	if cfg.WSReadLimit < minimumWSReadLimit || cfg.WSReadLimit > maximumWSReadLimit {
		return nil, fmt.Errorf("ws_read_limit must be between %d and %d", minimumWSReadLimit, maximumWSReadLimit)
	}
	if cfg.WSWriteWait <= 0 || cfg.WSWriteWait > maximumWSWriteWaitSeconds {
		return nil, fmt.Errorf("ws_write_wait_seconds must be between 1 and %d", maximumWSWriteWaitSeconds)
	}
	if cfg.WSPingPeriod <= 0 || cfg.WSPingPeriod > maximumWSPingPeriodSeconds {
		return nil, fmt.Errorf("ws_ping_period_seconds must be between 1 and %d", maximumWSPingPeriodSeconds)
	}
	if cfg.ChunkSize < minimumChunkSize || cfg.ChunkSize > maximumChunkSize {
		return nil, fmt.Errorf("chunk_size must be between %d and %d", minimumChunkSize, maximumChunkSize)
	}
	if cfg.ArtifactMaxFiles <= 0 {
		cfg.ArtifactMaxFiles = 128
	} else if cfg.ArtifactMaxFiles > 4096 {
		return nil, fmt.Errorf("artifact_max_files must not exceed 4096")
	}
	if cfg.ArtifactMaxTotalBytes <= 0 {
		cfg.ArtifactMaxTotalBytes = 64 << 20
	} else if cfg.ArtifactMaxTotalBytes > 4<<30 {
		return nil, fmt.Errorf("artifact_max_total_bytes must not exceed 4 GiB")
	}
	if cfg.WorkspaceCopyMaxFiles <= 0 {
		cfg.WorkspaceCopyMaxFiles = 20_000
	} else if cfg.WorkspaceCopyMaxFiles > 100_000 {
		return nil, fmt.Errorf("workspace_copy_max_files must not exceed 100000")
	}
	if cfg.WorkspaceCopyMaxTotalBytes <= 0 {
		cfg.WorkspaceCopyMaxTotalBytes = 1 << 30
	} else if cfg.WorkspaceCopyMaxTotalBytes > 8<<30 {
		return nil, fmt.Errorf("workspace_copy_max_total_bytes must not exceed 8 GiB")
	}
	if cfg.WorkspaceCopyMaxPathBytes <= 0 {
		cfg.WorkspaceCopyMaxPathBytes = 4096
	} else if cfg.WorkspaceCopyMaxPathBytes > 4096 {
		return nil, fmt.Errorf("workspace_copy_max_path_bytes must not exceed 4096")
	}
	if cfg.PersonalCacheMaxGenerations < 1 || cfg.PersonalCacheMaxGenerations > maximumPersonalCacheMaxGenerations {
		return nil, fmt.Errorf("personal_cache_max_generations must be between 1 and %d", maximumPersonalCacheMaxGenerations)
	}
	cfg.PersonalBuildResultReuse = strings.ToLower(strings.TrimSpace(cfg.PersonalBuildResultReuse))
	if cfg.PersonalBuildResultReuse == "" {
		cfg.PersonalBuildResultReuse = PersonalBuildResultReuseCompileOnly
	}
	if cfg.PersonalBuildResultReuse != PersonalBuildResultReuseCompileOnly && cfg.PersonalBuildResultReuse != PersonalBuildResultReuseOff {
		return nil, fmt.Errorf("personal_build_result_reuse must be compile-only or off")
	}
	if cfg.PersonalPersistReservationMB <= 0 {
		cfg.PersonalPersistReservationMB = 256
	}
	if cfg.PersonalPersistMaxFiles <= 0 {
		cfg.PersonalPersistMaxFiles = 250_000
	}
	if cfg.PersonalPersistReservationFiles <= 0 {
		cfg.PersonalPersistReservationFiles = 10_000
	}
	if cfg.PersonalPersistReservationFiles > cfg.PersonalPersistMaxFiles {
		return nil, fmt.Errorf("personal_persist_reservation_files must not exceed personal_persist_max_files")
	}
	if cfg.PersonalPersistScanIntervalMS <= 0 {
		cfg.PersonalPersistScanIntervalMS = 250
	}
	// Zero disables age-based eviction while quota-based LRU remains active.
	// Missing values retain Default()'s 30-day policy.
	if cfg.PersonalPersistRetentionDays < 0 {
		cfg.PersonalPersistRetentionDays = 30
	}
	if cfg.PersonalPersistCleanupIntervalMin <= 0 {
		cfg.PersonalPersistCleanupIntervalMin = 10
	}
	if cfg.PackageCatalogTimeoutSeconds <= 0 {
		cfg.PackageCatalogTimeoutSeconds = 8
	}
	if cfg.PackageCatalogMaxResponseBytes <= 0 {
		cfg.PackageCatalogMaxResponseBytes = 4 << 20
	}
	if cfg.PackageRuntimeProbeTimeoutSeconds <= 0 {
		cfg.PackageRuntimeProbeTimeoutSeconds = 3
	}
	if cfg.PackageRuntimeMetadataTTLSeconds <= 0 {
		cfg.PackageRuntimeMetadataTTLSeconds = 60 * 60
	}
	if cfg.PackagePlanTTLSeconds <= 0 {
		cfg.PackagePlanTTLSeconds = 15 * 60
	}
	if cfg.PackageOperationTimeoutSeconds <= 0 {
		cfg.PackageOperationTimeoutSeconds = 10 * 60
	}
	if cfg.PackagePlanCompletedTTLSeconds <= 0 {
		cfg.PackagePlanCompletedTTLSeconds = 60 * 60
	}
	minimumCompletedTTL := cfg.PackageOperationTimeoutSeconds + 60
	if cfg.PackagePlanCompletedTTLSeconds < minimumCompletedTTL {
		cfg.PackagePlanCompletedTTLSeconds = minimumCompletedTTL
	}
	if cfg.PackageOperationMaxPlans <= 0 {
		cfg.PackageOperationMaxPlans = 512
	}
	if cfg.PackageOperationMaxPlansPerUser <= 0 {
		cfg.PackageOperationMaxPlansPerUser = 32
	}
	if cfg.PackageOperationMaxPlansPerUser > cfg.PackageOperationMaxPlans {
		cfg.PackageOperationMaxPlansPerUser = cfg.PackageOperationMaxPlans
	}
	if cfg.PackagePlanStoreMaxBytes <= 0 {
		cfg.PackagePlanStoreMaxBytes = 64 << 20
	}
	if cfg.PackagePlanStoreMaxBytesPerUser <= 0 {
		cfg.PackagePlanStoreMaxBytesPerUser = 16 << 20
	}
	if cfg.PackagePlanStoreMaxBytesPerUser > cfg.PackagePlanStoreMaxBytes {
		cfg.PackagePlanStoreMaxBytesPerUser = cfg.PackagePlanStoreMaxBytes
	}
	if cfg.PackagePlanResultMaxBytes <= 0 {
		cfg.PackagePlanResultMaxBytes = 64 << 10
	} else if cfg.PackagePlanResultMaxBytes < minimumPackagePlanResultBytes {
		cfg.PackagePlanResultMaxBytes = minimumPackagePlanResultBytes
	}
	if strings.TrimSpace(cfg.PackageNodePNPMVersion) == "" {
		cfg.PackageNodePNPMVersion = nodetoolchain.DefaultPNPMVersion
	}
	normalizedPNPMVersion, pnpmVersionErr := nodetoolchain.NormalizePNPMVersion(cfg.PackageNodePNPMVersion)
	if pnpmVersionErr != nil {
		return nil, fmt.Errorf("package_node_pnpm_version is invalid: %w", pnpmVersionErr)
	}
	cfg.PackageNodePNPMVersion = normalizedPNPMVersion
	if cfg.PackageCenterEnabled {
		if len(cfg.PackageSources) == 0 {
			return nil, fmt.Errorf("package_center_enabled requires at least one package source")
		}
		seenPackageSources := make(map[string]string, len(cfg.PackageSources))
		configuredEcosystems := make(map[string]bool)
		fallbackSources := make(map[string]string)
		officialSources := make(map[string]string)
		for index := range cfg.PackageSources {
			source := &cfg.PackageSources[index]
			source.ID = strings.TrimSpace(source.ID)
			source.Ecosystem = strings.ToLower(strings.TrimSpace(source.Ecosystem))
			source.Kind = strings.ToLower(strings.TrimSpace(source.Kind))
			source.EquivalenceGroup = strings.TrimSpace(source.EquivalenceGroup)
			if source.ID == "" || seenPackageSources[source.ID] != "" {
				return nil, fmt.Errorf("package source IDs must be non-empty and unique")
			}
			seenPackageSources[source.ID] = source.Ecosystem
			configuredEcosystems[source.Ecosystem] = true
			if fallbackSources[source.Ecosystem] == "" {
				fallbackSources[source.Ecosystem] = source.ID
			}
			if source.Official && officialSources[source.Ecosystem] == "" {
				officialSources[source.Ecosystem] = source.ID
			}
			if source.Ecosystem != "python" && source.Ecosystem != "node" {
				return nil, fmt.Errorf("package source %s uses unsupported ecosystem %q", source.ID, source.Ecosystem)
			}
			if source.Kind != "official" && source.Kind != "mirror" {
				return nil, fmt.Errorf("package source %s kind must be official or mirror", source.ID)
			}
			expectedGroup := map[string]string{"python": "pypi", "node": "npm"}[source.Ecosystem]
			if source.EquivalenceGroup != expectedGroup {
				return nil, fmt.Errorf("package source %s must use the %s equivalence group", source.ID, expectedGroup)
			}
			for field, raw := range map[string]string{"catalog_url": source.CatalogURL, "install_url": source.InstallURL} {
				parsed, parseErr := url.Parse(strings.TrimSpace(raw))
				if parseErr != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
					return nil, fmt.Errorf("package source %s has invalid %s", source.ID, field)
				}
			}
		}
		if cfg.PackageDefaultSources == nil {
			cfg.PackageDefaultSources = make(map[string]string)
		}
		cfg.PackageDefaultSource = strings.TrimSpace(cfg.PackageDefaultSource)
		if cfg.PackageDefaultSources["python"] == "" {
			cfg.PackageDefaultSources["python"] = cfg.PackageDefaultSource
		}
		for ecosystem, sourceID := range cfg.PackageDefaultSources {
			normalizedEcosystem := strings.ToLower(strings.TrimSpace(ecosystem))
			sourceID = strings.TrimSpace(sourceID)
			if normalizedEcosystem != ecosystem || !configuredEcosystems[normalizedEcosystem] || seenPackageSources[sourceID] != normalizedEcosystem {
				return nil, fmt.Errorf("default package source for %s must reference a configured source in the same ecosystem", ecosystem)
			}
			cfg.PackageDefaultSources[ecosystem] = sourceID
		}
		for ecosystem := range configuredEcosystems {
			if cfg.PackageDefaultSources[ecosystem] == "" {
				cfg.PackageDefaultSources[ecosystem] = officialSources[ecosystem]
				if cfg.PackageDefaultSources[ecosystem] == "" {
					cfg.PackageDefaultSources[ecosystem] = fallbackSources[ecosystem]
				}
			}
		}
		cfg.PackageDefaultSource = cfg.PackageDefaultSources["python"]
	}
	if cfg.LSPMaxSessions <= 0 {
		cfg.LSPMaxSessions = 8
	}
	if cfg.LSPMaxSessionsPerUser <= 0 {
		cfg.LSPMaxSessionsPerUser = 2
	}
	if cfg.LSPIdleTTLSeconds <= 0 {
		cfg.LSPIdleTTLSeconds = 900
	}
	if cfg.LSPMaxMessageBytes <= 0 {
		cfg.LSPMaxMessageBytes = 1 << 20
	}
	if cfg.LSPBandwidthPerMinuteBytes <= 0 {
		cfg.LSPBandwidthPerMinuteBytes = 16 << 20
	}
	if cfg.LSPCacheQuotaMB <= 0 {
		cfg.LSPCacheQuotaMB = 1024
	}
	if cfg.LSPCacheRetentionDays <= 0 {
		cfg.LSPCacheRetentionDays = 7
	}
	if cfg.LSPMemoryLimit == "" {
		cfg.LSPMemoryLimit = "512m"
	}
	if cfg.LSPCPULimit == "" {
		cfg.LSPCPULimit = "1.0"
	}
	if cfg.DAPMaxSessions <= 0 {
		cfg.DAPMaxSessions = 1
	}
	if cfg.DAPMaxSessionsPerUser <= 0 {
		cfg.DAPMaxSessionsPerUser = 1
	}
	if cfg.DAPIdleTTLSeconds <= 0 {
		cfg.DAPIdleTTLSeconds = 900
	}
	if cfg.DAPMaxSessionSeconds <= 0 {
		cfg.DAPMaxSessionSeconds = 3600
	}
	if cfg.DAPHandshakeTimeoutSeconds <= 0 {
		cfg.DAPHandshakeTimeoutSeconds = 10
	}
	if cfg.DAPMaxMessageBytes <= 0 {
		cfg.DAPMaxMessageBytes = 1 << 20
	}
	if cfg.DAPBandwidthPerMinuteBytes <= 0 {
		cfg.DAPBandwidthPerMinuteBytes = 16 << 20
	}
	if cfg.DAPMemoryLimit == "" {
		cfg.DAPMemoryLimit = "384m"
	}
	if cfg.DAPCPULimit == "" {
		cfg.DAPCPULimit = "1.0"
	}
	if cfg.DAPWorkspaceCopyTimeoutSeconds <= 0 {
		cfg.DAPWorkspaceCopyTimeoutSeconds = 30
	}
	if cfg.DAPWorkspaceCopyMaxBytes <= 0 {
		cfg.DAPWorkspaceCopyMaxBytes = 512 << 20
	}
	if cfg.DAPChildWSPort <= 0 {
		cfg.DAPChildWSPort = 3102
	}
	if cfg.TerminalHandshakeTimeoutSeconds <= 0 {
		cfg.TerminalHandshakeTimeoutSeconds = 10
	}
	if cfg.TerminalIdleTTLSeconds <= 0 {
		cfg.TerminalIdleTTLSeconds = 900
	}
	if cfg.TerminalMaxSessionSeconds <= 0 {
		cfg.TerminalMaxSessionSeconds = 3600
	}
	if cfg.TerminalMaxMessageBytes <= 0 {
		cfg.TerminalMaxMessageBytes = 64 * 1024
	}
	if cfg.TerminalBandwidthPerMinuteBytes <= 0 {
		cfg.TerminalBandwidthPerMinuteBytes = 8 << 20
	}
	if cfg.TerminalWorkspaceCopyTimeoutSeconds <= 0 {
		cfg.TerminalWorkspaceCopyTimeoutSeconds = 30
	}
	if cfg.TerminalWorkspaceCopyMaxBytes <= 0 {
		cfg.TerminalWorkspaceCopyMaxBytes = 512 << 20
	}
	if cfg.TLSRequired && !cfg.TLSEnabled {
		return nil, fmt.Errorf("tls_required requires tls_enabled=true")
	}
	if cfg.TLSEnabled && (strings.TrimSpace(cfg.TLSCertFile) == "" || strings.TrimSpace(cfg.TLSKeyFile) == "") {
		return nil, fmt.Errorf("tls_enabled requires tls_cert_file and tls_key_file")
	}

	return cfg, nil
}

func normalizeUserIdentities(cfg *Config) error {
	username := cfg.RootUser.Username
	if username == "" {
		username = "root"
	}
	if err := auth.ValidateUsername(username); err != nil {
		return fmt.Errorf("root_user.username: %w", err)
	}
	cfg.RootUser.Username = username
	seen := make(map[string]struct{}, len(cfg.Users))
	for index := range cfg.Users {
		userID := cfg.Users[index].ID
		// Persisted account IDs may be UUIDs (the registration path uses a UUID
		// primary key), while config seeded users also need to accept those same
		// IDs for controlled API-key rotation and quota reconciliation. Validate
		// the filesystem-safe ID contract rather than the shorter display-name
		// username contract.
		if err := auth.ValidateUserID(userID); err != nil {
			return fmt.Errorf("users[%d].id: %w", index, err)
		}
		identityKey := strings.ToLower(userID)
		if _, exists := seen[identityKey]; exists {
			return fmt.Errorf("users[%d].id duplicates another configured user", index)
		}
		seen[identityKey] = struct{}{}
		cfg.Users[index].ID = userID
	}
	return nil
}

func stripDocumentationFields(data json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return data, nil
	}
	switch trimmed[0] {
	case '{':
		var object map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &object); err != nil {
			return nil, err
		}
		for key, value := range object {
			if strings.HasPrefix(key, "_") {
				delete(object, key)
				continue
			}
			cleaned, err := stripDocumentationFields(value)
			if err != nil {
				return nil, err
			}
			object[key] = cleaned
		}
		return json.Marshal(object)
	case '[':
		var array []json.RawMessage
		if err := json.Unmarshal(trimmed, &array); err != nil {
			return nil, err
		}
		for index, value := range array {
			cleaned, err := stripDocumentationFields(value)
			if err != nil {
				return nil, err
			}
			array[index] = cleaned
		}
		return json.Marshal(array)
	default:
		return append(json.RawMessage(nil), trimmed...), nil
	}
}

func applyProjectSnapshotOverrides(cfg *Config) error {
	fields := map[string]*int64{
		"BOBOCLOUD_PROJECT_SNAPSHOT_CAPACITY_BYTES": &cfg.ProjectSnapshotCapacityBytes,
		"BOBOCLOUD_PROJECT_SNAPSHOT_RESERVE_BYTES":  &cfg.ProjectSnapshotReserveBytes,
	}
	for name, target := range fields {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			parsed, err := strconv.ParseInt(value, 10, 64)
			if err != nil || parsed <= 0 {
				return fmt.Errorf("%s must be a positive byte count", name)
			}
			*target = parsed
		}
	}
	if cfg.ProjectSnapshotCapacityBytes <= 0 || cfg.ProjectSnapshotReserveBytes <= 0 {
		return fmt.Errorf("project snapshot capacity and reserve must be positive byte counts")
	}
	return nil
}

func applyPersonalCacheV2EnvOverrides(cfg *Config) error {
	if strings.TrimSpace(os.Getenv("BOBOCLOUD_PERSONAL_DEPENDENCY_SCOPE")) != "" {
		return fmt.Errorf("BOBOCLOUD_PERSONAL_DEPENDENCY_SCOPE was removed with cache-v2")
	}
	if value := strings.TrimSpace(os.Getenv("BOBOCLOUD_PERSONAL_CACHE_MAX_GENERATIONS")); value != "" {
		generations, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("BOBOCLOUD_PERSONAL_CACHE_MAX_GENERATIONS must be an integer: %w", err)
		}
		cfg.PersonalCacheMaxGenerations = generations
	}
	if value := strings.TrimSpace(os.Getenv("BOBOCLOUD_PERSONAL_BUILD_CACHE_ENABLED")); value != "" {
		enabled, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("BOBOCLOUD_PERSONAL_BUILD_CACHE_ENABLED must be a boolean: %w", err)
		}
		cfg.PersonalBuildCacheEnabled = enabled
	}
	if value := strings.TrimSpace(os.Getenv("BOBOCLOUD_PERSONAL_BUILD_RESULT_REUSE")); value != "" {
		cfg.PersonalBuildResultReuse = value
	}
	return nil
}

// applyEnvOverrides 用环境变量覆盖配置值。
func applyEnvOverrides(cfg *Config) {
	if v := os.Getenv("BOBOCLOUD_DATA_DIR"); v != "" {
		cfg.DataDir = v
	}
	if v := os.Getenv("BOBOCLOUD_SERVER_ROOT"); v != "" {
		cfg.ServerRoot = v
	}
	if v := os.Getenv("BOBOCLOUD_HTTP_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.HTTPPort = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_WS_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.WSPort = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_HTTP_READ_HEADER_TIMEOUT_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.HTTPReadHeaderTimeoutSeconds = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_HTTP_REQUEST_BODY_TIMEOUT_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.HTTPRequestBodyTimeoutSeconds = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_EXECUTION_MAX_SESSION_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.ExecutionMaxSessionSeconds = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_ARTIFACT_MAX_FILES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.ArtifactMaxFiles = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_ARTIFACT_MAX_TOTAL_BYTES"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			cfg.ArtifactMaxTotalBytes = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_WORKSPACE_COPY_MAX_FILES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.WorkspaceCopyMaxFiles = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_WORKSPACE_COPY_MAX_TOTAL_BYTES"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			cfg.WorkspaceCopyMaxTotalBytes = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_WORKSPACE_COPY_MAX_PATH_BYTES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.WorkspaceCopyMaxPathBytes = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_HTTP_IDLE_TIMEOUT_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.HTTPIdleTimeoutSeconds = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_HTTP_MAX_HEADER_BYTES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.HTTPMaxHeaderBytes = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_SHUTDOWN_GRACE_PERIOD_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.ShutdownGracePeriodSeconds = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_USER_DELETION_CLEANUP_RETRY_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.UserDeletionCleanupRetrySeconds = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("BOBOCLOUD_DOCKER_CONTAINER_RESET_STRATEGY")); v != "" {
		cfg.DockerContainerResetStrategy = v
	}
	if v := os.Getenv("BOBOCLOUD_TERMINAL_IDLE_TTL_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.TerminalIdleTTLSeconds = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_TERMINAL_MAX_SESSION_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.TerminalMaxSessionSeconds = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_TERMINAL_WORKSPACE_COPY_TIMEOUT_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.TerminalWorkspaceCopyTimeoutSeconds = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_TERMINAL_WORKSPACE_COPY_MAX_BYTES"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			cfg.TerminalWorkspaceCopyMaxBytes = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_DAP_CHILD_WS_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.DAPChildWSPort = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_TLS_ENABLED"); v != "" {
		cfg.TLSEnabled = v == "true" || v == "1"
	}
	if v := os.Getenv("BOBOCLOUD_TLS_REQUIRED"); v != "" {
		cfg.TLSRequired = v == "true" || v == "1"
	}
	if v := os.Getenv("BOBOCLOUD_TLS_CERT_FILE"); v != "" {
		cfg.TLSCertFile = v
	}
	if v := os.Getenv("BOBOCLOUD_TLS_KEY_FILE"); v != "" {
		cfg.TLSKeyFile = v
	}
	if v := os.Getenv("BOBOCLOUD_PUBLIC_HOST"); v != "" {
		cfg.PublicHost = v
	}
	if v := os.Getenv("BOBOCLOUD_SYNC_SFTP_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.SyncSFTPPort = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_ROOT_SSH_CREDENTIAL_FILE"); v != "" {
		cfg.RootSSHCredentialFile = v
	}
	if v := os.Getenv("BOBOCLOUD_ENROLLMENT_FILE"); v != "" {
		cfg.EnrollmentFile = v
	}
	if v := os.Getenv("BOBOCLOUD_LOG_LEVEL"); v != "" {
		cfg.LogLevel = v
	}
	if v := os.Getenv("BOBOCLOUD_AUTH_ENABLED"); v == "true" || v == "1" {
		cfg.AuthEnabled = true
	}
	if v := os.Getenv("BOBOCLOUD_AUTH_MODE"); v == "single" || v == "multi" {
		cfg.AuthMode = v
	}
	if v := os.Getenv("BOBOCLOUD_ADMIN_API_KEY"); v != "" {
		cfg.AdminAPIKey = v
	}
	if v := os.Getenv("BOBOCLOUD_DOCKER_MAX_CONCURRENT_STARTS"); v != "" {
		// Invalid values become zero so Load rejects the configuration rather
		// than silently dropping an operator-specified startup limit.
		cfg.DockerMaxConcurrentStarts, _ = strconv.Atoi(v)
	}

	if v := os.Getenv("BOBOCLOUD_RUN_OUTPUT_RETAINED_BYTES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.RunOutputRetainedBytes = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_PERSONAL_PERSIST_RESERVATION_MB"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.PersonalPersistReservationMB = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_PERSONAL_PERSIST_MAX_FILES"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			cfg.PersonalPersistMaxFiles = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_PERSONAL_PERSIST_RESERVATION_FILES"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			cfg.PersonalPersistReservationFiles = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_PACKAGE_RUNTIME_PROBE_TIMEOUT_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.PackageRuntimeProbeTimeoutSeconds = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_PACKAGE_RUNTIME_METADATA_TTL_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.PackageRuntimeMetadataTTLSeconds = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("BOBOCLOUD_PACKAGE_NODE_PNPM_VERSION")); v != "" {
		cfg.PackageNodePNPMVersion = v
	}
	if v := os.Getenv("BOBOCLOUD_TEAM_CACHE_QUOTA_MB"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.TeamCacheDefaultQuotaMB = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_LSP_ENABLED"); v != "" {
		cfg.LSPEnabled = v == "true" || v == "1"
	}
	if v := os.Getenv("BOBOCLOUD_LSP_MANIFEST"); v != "" {
		cfg.LSPManifestPath = v
	}
	if v := os.Getenv("BOBOCLOUD_LSP_MAX_SESSIONS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.LSPMaxSessions = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_LSP_MAX_SESSIONS_PER_USER"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.LSPMaxSessionsPerUser = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_LSP_CACHE_QUOTA_MB"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.LSPCacheQuotaMB = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_LSP_MEMORY_LIMIT"); v != "" {
		cfg.LSPMemoryLimit = v
	}
	if v := os.Getenv("BOBOCLOUD_LSP_CPU_LIMIT"); v != "" {
		cfg.LSPCPULimit = v
	}
	if v := os.Getenv("BOBOCLOUD_DAP_ENABLED"); v != "" {
		cfg.DAPEnabled = v == "true" || v == "1"
	}
	if v := os.Getenv("BOBOCLOUD_DAP_MANIFEST"); v != "" {
		cfg.DAPManifestPath = v
	}
	if v := os.Getenv("BOBOCLOUD_DAP_MAX_SESSIONS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.DAPMaxSessions = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_DAP_MAX_SESSIONS_PER_USER"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.DAPMaxSessionsPerUser = n
		}
	}
	if v := os.Getenv("BOBOCLOUD_DAP_MEMORY_LIMIT"); v != "" {
		cfg.DAPMemoryLimit = v
	}
	if v := os.Getenv("BOBOCLOUD_DAP_CPU_LIMIT"); v != "" {
		cfg.DAPCPULimit = v
	}
	if v := os.Getenv("BOBOCLOUD_DAP_NETWORK_ENABLED"); v != "" {
		cfg.DAPNetworkEnabled = v == "true" || v == "1"
	}
}

// WriteDefault 将默认配置写入指定路径的 JSON 文件。
func WriteDefault(path string) error {
	cfg := Default()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

// Duration 辅助方法

// SessionTTLDuration 返回 SessionTTL 的 time.Duration。
func (c *Config) SessionTTLDuration() time.Duration {
	return time.Duration(c.SessionTTL) * time.Second
}

// SessionCleanupDuration 返回清理间隔的 time.Duration。
func (c *Config) SessionCleanupDuration() time.Duration {
	return time.Duration(c.SessionCleanupInterval) * time.Second
}

// CompileTimeoutDuration 返回编译超时的 time.Duration。
func (c *Config) CompileTimeoutDuration() time.Duration {
	return time.Duration(c.DefaultCompileTimeout) * time.Second
}

// RunTimeoutDuration 返回运行超时的 time.Duration。
func (c *Config) RunTimeoutDuration() time.Duration {
	return time.Duration(c.DefaultRunTimeout) * time.Second
}

// ExecutionMaxSessionDuration is the shared wall-clock budget for validation,
// admission, workspace preparation, setup, execution, and artifact publishing.
func (c *Config) ExecutionMaxSessionDuration() time.Duration {
	if c == nil || c.ExecutionMaxSessionSeconds <= 0 {
		return 10 * time.Minute
	}
	return time.Duration(c.ExecutionMaxSessionSeconds) * time.Second
}

func (c *Config) HTTPRequestBodyTimeout() time.Duration {
	if c == nil || c.HTTPRequestBodyTimeoutSeconds <= 0 {
		return 15 * time.Second
	}
	return time.Duration(c.HTTPRequestBodyTimeoutSeconds) * time.Second
}

// WSWriteWaitDuration 返回 WebSocket 写超时的 time.Duration。
func (c *Config) WSWriteWaitDuration() time.Duration {
	if c == nil || c.WSWriteWait <= 0 {
		return 10 * time.Second
	}
	if c.WSWriteWait > maximumWSWriteWaitSeconds {
		return maximumWSWriteWaitSeconds * time.Second
	}
	return time.Duration(c.WSWriteWait) * time.Second
}

// WSPingDuration 返回 WebSocket ping 间隔的 time.Duration。
func (c *Config) WSPingDuration() time.Duration {
	if c == nil || c.WSPingPeriod <= 0 {
		return 30 * time.Second
	}
	if c.WSPingPeriod > maximumWSPingPeriodSeconds {
		return maximumWSPingPeriodSeconds * time.Second
	}
	return time.Duration(c.WSPingPeriod) * time.Second
}

func (c *Config) WSReadLimitBytes() int64 {
	if c == nil || c.WSReadLimit <= 0 {
		return 65536
	}
	if c.WSReadLimit < minimumWSReadLimit {
		return minimumWSReadLimit
	}
	if c.WSReadLimit > maximumWSReadLimit {
		return maximumWSReadLimit
	}
	return int64(c.WSReadLimit)
}

func (c *Config) ChunkSizeBytes() int {
	if c == nil || c.ChunkSize <= 0 {
		return 200000
	}
	if c.ChunkSize < minimumChunkSize {
		return minimumChunkSize
	}
	if c.ChunkSize > maximumChunkSize {
		return maximumChunkSize
	}
	return c.ChunkSize
}

func (c *Config) HTTPReadHeaderTimeout() time.Duration {
	return time.Duration(c.HTTPReadHeaderTimeoutSeconds) * time.Second
}

func (c *Config) HTTPIdleTimeout() time.Duration {
	return time.Duration(c.HTTPIdleTimeoutSeconds) * time.Second
}

func (c *Config) ShutdownGracePeriod() time.Duration {
	return time.Duration(c.ShutdownGracePeriodSeconds) * time.Second
}

func (c *Config) UserDeletionCleanupRetryInterval() time.Duration {
	return time.Duration(c.UserDeletionCleanupRetrySeconds) * time.Second
}

// TerminalHandshakeDuration returns the terminal start-frame deadline.
func (c *Config) TerminalHandshakeDuration() time.Duration {
	if c == nil || c.TerminalHandshakeTimeoutSeconds <= 0 {
		return 10 * time.Second
	}
	return time.Duration(c.TerminalHandshakeTimeoutSeconds) * time.Second
}

// TerminalIdleDuration returns the maximum period without client or process
// activity before an interactive terminal is stopped.
func (c *Config) TerminalIdleDuration() time.Duration {
	if c == nil || c.TerminalIdleTTLSeconds <= 0 {
		return 15 * time.Minute
	}
	return time.Duration(c.TerminalIdleTTLSeconds) * time.Second
}

// TerminalMaxSessionDuration returns the hard upper bound for one terminal.
func (c *Config) TerminalMaxSessionDuration() time.Duration {
	if c == nil || c.TerminalMaxSessionSeconds <= 0 {
		return time.Hour
	}
	return time.Duration(c.TerminalMaxSessionSeconds) * time.Second
}

// TerminalMaxMessageLimit bounds one terminal WebSocket frame.
func (c *Config) TerminalMaxMessageLimit() int64 {
	if c == nil || c.TerminalMaxMessageBytes <= 0 {
		return 64 * 1024
	}
	return int64(c.TerminalMaxMessageBytes)
}

// TerminalBandwidthLimit bounds aggregate terminal traffic per minute.
func (c *Config) TerminalBandwidthLimit() int64 {
	if c == nil || c.TerminalBandwidthPerMinuteBytes <= 0 {
		return 8 << 20
	}
	return c.TerminalBandwidthPerMinuteBytes
}

// TerminalWorkspaceCopyTimeoutDuration bounds staging one isolated terminal
// workspace before Docker receives it.
func (c *Config) TerminalWorkspaceCopyTimeoutDuration() time.Duration {
	if c == nil || c.TerminalWorkspaceCopyTimeoutSeconds <= 0 {
		return 30 * time.Second
	}
	return time.Duration(c.TerminalWorkspaceCopyTimeoutSeconds) * time.Second
}

// TerminalWorkspaceCopyLimit bounds the source bytes staged for one terminal.
func (c *Config) TerminalWorkspaceCopyLimit() int64 {
	if c == nil || c.TerminalWorkspaceCopyMaxBytes <= 0 {
		return 512 << 20
	}
	return c.TerminalWorkspaceCopyMaxBytes
}

// TerminalTimeoutDuration 返回终端命令超时的 time.Duration。
func (c *Config) TerminalTimeoutDuration() time.Duration {
	return time.Duration(c.DockerTerminalTimeout) * time.Second
}

// PoolReplenishDuration 返回补池间隔的 time.Duration。
func (c *Config) PoolReplenishDuration() time.Duration {
	return time.Duration(c.DockerPoolReplenishInterval) * time.Second
}

func (c *Config) PersonalPersistScanInterval() time.Duration {
	return time.Duration(c.PersonalPersistScanIntervalMS) * time.Millisecond
}

func (c *Config) PersonalPersistRetention() time.Duration {
	return time.Duration(c.PersonalPersistRetentionDays) * 24 * time.Hour
}
