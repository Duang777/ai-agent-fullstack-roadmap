package hybrid

// Doc 是知识库里的一篇文档。练习用一个 Agent 平台运维手册：中文为主，夹着错误码和配置项，和国内团队的真实文档很像。
type Doc struct{ ID, Title, Text string }

var Corpus = []Doc{
	{"d01", "网关上游超时", "网关返回 E5041 表示上游服务在 proxy.read_timeout 内没有响应，默认 60 秒。先看上游服务的延迟，再考虑调大这个配置。"},
	{"d02", "数据库语句超时", "Postgres 的 statement_timeout 设为 5s，慢查询会被取消，日志里出现 canceling statement due to statement timeout。给慢查询加索引，不要直接调大。"},
	{"d03", "模型请求超时", "调用模型 API 时客户端超时设为 120 秒。推理模型思考时间长，用流式输出可以避免中途被断开。对应错误码 E5042。"},
	{"d04", "WebSocket 空闲断开", "网关的 WebSocket 空闲超过 30 秒没有任何帧就会被断开，客户端每 20 秒发一次 ping 保活。"},
	{"d05", "接口限流 429", "接口返回 429 表示触发了限流，每个 API key 每分钟 600 次。响应头 retry-after 告诉你多久后重试。"},
	{"d06", "模型供应商配额用尽", "上游模型供应商返回 E7310（配额用尽）时，按指数退避重试，最多 5 次，仍失败就切换到备用供应商。"},
	{"d07", "鉴权失败 401", "请求头缺少 Authorization 或 token 过期会返回 401，错误码 E4011。用 refresh token 换新的 access token。"},
	{"d08", "权限不足 403", "403 表示凭证有效但没有权限访问该知识库，错误码 E4031，需要管理员在控制台授予 reader 角色。"},
	{"d09", "Worker 内存溢出", "Agent worker 被 OOMKilled，通常是一次把整个文件读进内存。把 max_file_bytes 设为 10MB，大文件分块读取。"},
	{"d10", "推理服务显存不足", "vLLM 启动报 CUDA out of memory，把 gpu_memory_utilization 降到 0.85，或者减小 max_num_seqs。"},
	{"d11", "向量库磁盘写满", "向量库节点磁盘使用超过 90% 会拒绝写入，错误码 E5070。清理旧快照或者扩容。"},
	{"d12", "金丝雀发布", "发布新版本用金丝雀，先放 5% 流量，观察错误率 15 分钟再全量。命令 make deploy ENV=prod。"},
	{"d13", "版本回滚", "发布后错误率升高时执行 make rollback，回到上一个镜像 tag，回滚不需要重新构建。"},
	{"d14", "Prompt 缓存命中率", "缓存命中率低时检查 system prompt 前缀是否稳定，时间戳要放在最后。cache_read_tokens 字段显示命中的 token 数。"},
	{"d15", "Redis 连接数上限", "日志出现 ERR max number of clients reached，说明 Redis 连接数到了上限 10000。检查是不是每个请求都新建连接，改用连接池。"},
	{"d16", "数据库连接池", "pgxpool 的 max_conns 默认取 4 和 CPU 核数中较大的那个，连接耗尽时请求会排队等待。"},
	{"d17", "TLS 证书过期", "证书过期会导致客户端报 x509: certificate has expired。cert-manager 会在到期前 30 天自动续期，检查 Certificate 资源的状态。"},
	{"d18", "服务发现失败", "服务间调用报 no such host，多半是 DNS 解析失败，检查 CoreDNS 的 Pod 是否在反复重启。"},
	{"d19", "任务队列积压", "任务队列积压超过 1000 条会触发告警 QueueBacklogHigh。扩容 worker，或者检查是否有任务卡住。"},
	{"d20", "延迟告警规则", "Prometheus 告警规则写在 alerts.yaml，P99 延迟超过 2 秒并持续 5 分钟就发 PagerDuty。"},
	{"d21", "链路追踪", "每个请求带 traceparent 头，用 OpenTelemetry 为每次模型调用和工具调用记录一个 span。"},
	{"d22", "模型费用统计", "每天的模型费用记在 cost_daily 表，按租户汇总 input_tokens 和 output_tokens。单个租户日费用超过 200 美元会告警。"},
	{"d23", "更换 embedding 模型", "更换 embedding 模型必须重新生成全部向量，新旧向量不能放在同一个索引里比较。"},
	{"d24", "过滤查询结果变少", "带过滤条件的向量查询返回结果不足时，打开 hnsw.iterative_scan。"},
	{"d25", "数据库备份", "Postgres 每天 03:00 做全量备份到对象存储，保留 14 天，每月做一次恢复演练。"},
	{"d26", "Worker 反复崩溃", "worker 进程 panic 后会被 supervisor 拉起，连续崩溃 3 次进入 CrashLoopBackOff，先看最后一次 panic 的堆栈。"},
	{"d27", "工具调用幂等", "工具调用重试前必须带 idempotency_key，否则扣款类操作可能执行两次。"},
	{"d28", "知识库不存在 404", "访问已删除的知识库返回 404，错误码 E4041。删除后 7 天内可以在回收站恢复。"},
	{"d29", "日志采集", "应用日志以 JSON 输出到 stdout，由 Vector 采集写入 Loki，保留 30 天。"},
	{"d30", "配置热更新", "修改 config.yaml 后给进程发 SIGHUP 就会重新加载配置，不用重启服务。"},
}

// Lexicon 是玩具语义模型的同义词表：每个概念一组说法。编号、配置项一个都没有。
var Lexicon = map[string][]string{
	"timeout":    {"超时", "timeout", "太慢", "卡住", "等不到", "没响应", "没有响应"},
	"ratelimit":  {"限流", "rate limit", "429", "请求太多", "配额", "被拒绝"},
	"auth":       {"鉴权", "认证", "token", "登录", "凭证", "api key", "authorization"},
	"permission": {"权限", "forbidden", "403", "授予"},
	"memory":     {"内存", "oom", "memory", "显存", "爆了"},
	"gpu":        {"gpu", "显卡", "cuda", "显存"},
	"disk":       {"磁盘", "硬盘", "存储空间", "写满"},
	"deploy":     {"部署", "发布", "上线", "deploy", "新版本"},
	"rollback":   {"回滚", "撤回", "回退", "rollback"},
	"cache":      {"缓存", "cache", "命中"},
	"db":         {"数据库", "postgres", "sql", "pg"},
	"conn":       {"连接", "连接池", "connection", "clients"},
	"websocket":  {"websocket", "长连接"},
	"idle":       {"空闲", "idle", "没消息", "保活", "掉线"},
	"retry":      {"重试", "retry", "再试"},
	"cost":       {"费用", "成本", "账单", "多少钱", "花钱", "美元"},
	"log":        {"日志", "log"},
	"trace":      {"链路", "trace", "追踪", "span"},
	"alert":      {"告警", "报警", "alert", "pagerduty"},
	"cert":       {"证书", "tls", "https", "ssl", "安全连接"},
	"dns":        {"dns", "域名解析", "解析不了", "no such host"},
	"queue":      {"队列", "积压", "堆积"},
	"model":      {"模型", "model", "推理"},
	"vector":     {"向量", "embedding"},
	"index":      {"索引", "index"},
	"notfound":   {"404", "不存在", "找不到", "已删除"},
	"crash":      {"崩溃", "panic", "挂了", "重启", "拉起"},
	"config":     {"配置", "设置", "参数"},
	"backup":     {"备份", "恢复", "快照", "回收站"},
}

// Queries 是带标注的评测集：编号类（BM25 擅长）、换说法类（向量擅长）、两者都有。
var Queries = []Query{
	{"E5041", []string{"d01"}, "id"},
	{"E4031 是什么意思", []string{"d08"}, "id"},
	{"proxy.read_timeout 默认多少", []string{"d01"}, "id"},
	{"statement_timeout", []string{"d02"}, "id"},
	{"OOMKilled 怎么办", []string{"d09"}, "id"},
	{"E7310", []string{"d06"}, "id"},
	{"x509 报错", []string{"d17"}, "id"},
	{"QueueBacklogHigh", []string{"d19"}, "id"},

	{"长连接一会儿没消息就掉线", []string{"d04"}, "para"},
	{"上线新版本后出问题怎么撤回", []string{"d13"}, "para"},
	{"显卡爆了跑不起来", []string{"d10"}, "para"},
	{"网站打不开，提示安全连接失败", []string{"d17"}, "para"},
	{"请求太多被拒绝了", []string{"d05"}, "para"},
	{"每天花多少钱在哪看", []string{"d22"}, "para"},
	{"服务老是挂了又被拉起来", []string{"d26"}, "para"},
	{"域名解析不了", []string{"d18"}, "para"},

	{"429 之后多久可以再试", []string{"d05"}, "mixed"},
	{"E4011 登录过期", []string{"d07"}, "mixed"},
	{"换了 embedding 模型旧数据还能用吗", []string{"d23"}, "mixed"},
	{"pgxpool 连接不够用", []string{"d16"}, "mixed"},
	{"E4041 回收站", []string{"d28"}, "mixed"},
	{"知识库没权限 403", []string{"d08"}, "mixed"},
	{"E5042 推理太慢", []string{"d03"}, "mixed"},
	{"make rollback 要重新构建吗", []string{"d13"}, "mixed"},
}

// DocText 是建索引用的文本：标题 + 正文。
func DocText(d Doc) string { return d.Title + "\n" + d.Text }

// Indexes 用整个语料建好 BM25 和向量两个索引。
func Indexes() (*BM25, *DenseIndex, map[string]string) {
	bm := NewBM25()
	dn := &DenseIndex{E: NewConceptEmbedder(Lexicon)}
	text := map[string]string{}
	for _, d := range Corpus {
		bm.Add(d.ID, DocText(d))
		dn.Add(d.ID, DocText(d))
		text[d.ID] = DocText(d)
	}
	return bm, dn, text
}
