# 育种站发芽纸卷检验闭环服务

## 项目目标

实现一个面向育种站的纯 Go HTTP 后端，管理标准发芽纸卷试验从规程登记、批次建档、重复组多人观测、复核冻结到最终判级的完整闭环。项目使用 SQLite 持久化批次、观测版本、规程快照、结论和事务发件箱；通过数据库事务、唯一约束、幂等键与乐观锁处理并发，通过可注入时钟确定截止行为，通过整数或定点数完成全部判级计算。建议形成约 20—26 个生产 Go 文件、2000—3000 行有效生产代码（目标约 2500 行），划分为 cmd/server、internal/protocol、internal/batch、internal/observation、internal/grading、internal/storage、internal/httpapi 等至少 4 个有实际职责的包；仓库包含 go.mod、数据库迁移、README，以及支持 linux/amd64 和 linux/arm64 的多阶段 Docker 构建配置。

## 端到端业务流程

1. 规程管理员登记检验规程版本：定义观察日次、每重复组样本数、要求的重复组编号、发芽率计算口径、定点精度、舍入方式、离散度阈值、复检条件和等级区间；已被批次引用的版本不可原地修改，只能新增版本。
2. 工作人员按指定规程版本创建试验批，系统复制不可变规程快照，记录重复组集合、检验员授权名单、计划观察日、可控截止时间和初始乐观版本，批次进入“采集中”。
3. 获授权检验员按重复组和观察日次提交正常苗、异常苗、硬实粒、腐烂粒、未发芽粒计数，并携带幂等键和预期批次版本；系统在事务内校验非负计数、样本守恒、日次合法性和状态权限，再追加观测版本而非覆盖旧记录。
4. 同一幂等键与相同请求再次提交时返回原提交结果；同键不同载荷返回幂等冲突。修改观测必须引用当前观测版本并说明修订原因，成功后追加新版本；过期版本、已冻结批次或截止后的修订均被拒绝。
5. 并发汇聚器在每次有效提交后重算到齐情况：所有必需重复组均存在当前有效观测时，将批次从“采集中”推进到“待复核”；未全部到齐但注入时钟达到截止时间时，也推进到“待复核”，并显式记录缺失重复组及截止触发原因。
6. 复核员检查汇聚摘要后执行冻结；状态机在单个事务内锁定规程快照和各重复组最新观测版本，生成输入摘要哈希，并将批次推进为“已冻结”。若待复核后又被允许退回采集，必须在截止前由复核员执行，且每次迁移都写入审计记录。
7. 判级引擎读取冻结快照，以整数或定点数计算各重复组发芽率、批次总发芽率、最大最小差或规程指定离散度、复检原因和最终等级；成功后写入不可变结论及事务发件箱并将状态推进到“已判级”。无法满足规程时返回明确错误且保持“已冻结”，不产生半成品结论。
8. 结果接口查询批次状态、当前观测与完整版本史、冻结输入摘要和最终结论。结论发布器消费事务发件箱并记录稳定发布标识；进程重启后可继续未完成发布，同一结论不会重复发布。批次在判级前可因明确原因作废；作废和已判级均为终态。

## 核心组件与职责

1. 规程解析器：解析并验证版本化 JSON 规程，规范化等级区间、日次、定点比例和舍入策略，生成稳定摘要；拒绝缺失字段、区间重叠、样本数非法和未知舍入规则。
2. 批次状态机：集中定义采集中、待复核、已冻结、已判级、作废五种状态及合法迁移，结合角色、截止时间、批次版本和迁移原因执行事务化状态变更与审计。
3. 观测版本仓：持久化观测追加版本、当前版本指针和幂等请求记录，实施样本守恒、唯一约束、乐观版本控制，并提供冻结时的一致性快照。
4. 并发汇聚器：在并发提交完成后判断必需重复组是否到齐，使用可注入时钟处理截止触发，并以条件更新保证只有一个调用者成功推动状态。
5. 判级引擎：依据冻结规程和观测快照进行定点聚合、舍入、离散度判断、复检判定与等级匹配，生成含输入摘要哈希的不可变结论。
6. 结果接口：提供 HTTP JSON API、统一业务错误映射、批次与历史查询、冻结和判级命令，并通过事务发件箱实现可恢复且去重的结论发布。

## 领域规则与不变量

1. 每个重复组的正常苗、异常苗、硬实粒、腐烂粒和未发芽粒必须为非负整数，其总和必须严格等于规程规定的每组样本数；否则返回 COUNT_CONSERVATION_FAILED。
2. 观测日次必须属于批次规程快照声明的日次；重复组编号必须属于批次要求集合，提交者必须在授权检验员名单内。一个重复组可存在多个历史版本，但任何时刻只有最高版本为当前有效输入。
3. 所有写命令都携带请求幂等键；键在命令作用域内唯一。完全相同的重试返回首次响应，不再次新增观测、迁移或结论；相同键配合不同规范化载荷返回 IDEMPOTENCY_KEY_REUSED。
4. 观测修订同时携带预期观测版本和预期批次版本。任一版本不匹配均返回 VERSION_CONFLICT，事务不得部分写入；修订必须保留旧版本、修订人、原因和时间。
5. 批次严格使用五态状态机：采集中可到待复核或作废；待复核可在截止前退回采集中、进入已冻结或作废；已冻结只能进入已判级或作废；已判级和作废不能再迁移。越权或非法迁移返回 INVALID_STATE_TRANSITION。
6. 截止判断只依赖注入的 Clock。达到截止时间后，汇聚器可以在重复组不齐时推进待复核并记录缺失组；截止后不得接受新观测或修订。测试不得依赖真实等待。
7. 冻结事务固定规程版本、每个重复组当前观测版本、缺失组、触发方式和规范化输入摘要哈希。冻结后任何输入不可变化，判级必须只读冻结快照，不得读取后来状态。
8. 发芽率以规程定义的合格类别之和除以样本基数，用整数分子、分母和定点缩放表示；舍入仅在规程指定阶段按 half-up、half-even 或 truncate 执行。离散度、阈值比较和等级边界禁止使用 float。
9. 若缺少规程快照、冻结输入不足且规程不允许缺组、等级区间无匹配或舍入规则未知，返回 PROTOCOL_UNAVAILABLE 或 GRADING_UNDEFINED，批次保留在已冻结状态且不写结论。
10. 同一批次最多生成一个结论。结论正文、规程摘要、输入摘要、计算明细、复检标记、最终等级和生成时间一经写入不可更新；发布采用结论 ID 作为去重键，数据库重启恢复不得造成重复发布。

## 数据模型与持久化

1. ProtocolVersion：id、protocol_code、version、effective_from、raw_document、normalized_document、sample_size_per_replicate、required_replicates、observation_days、scale、rounding_mode、dispersion_limit、retest_rules、grade_bands、digest、created_at；protocol_code 与 version 唯一。
2. Batch：id、station_code、seed_lot_ref、protocol_version_id、protocol_digest、state、version、authorized_inspectors、scheduled_observation_date、deadline_at、review_reason、created_at、updated_at；version 用于条件更新。
3. ObservationVersion：id、batch_id、replicate_no、version、observation_day、normal_count、abnormal_count、hard_count、rotten_count、ungerminated_count、inspector_id、revision_reason、supersedes_id、created_at；batch_id、replicate_no、version 唯一。
4. IdempotencyRecord：scope、idempotency_key、request_digest、response_status、response_body、resource_id、created_at；scope 与 idempotency_key 唯一，用于确定性重放响应。
5. BatchTransition：id、batch_id、from_state、to_state、batch_version、actor_id、reason、trigger_kind、occurred_at，记录人工迁移、组齐触发和截止触发。
6. FrozenSnapshot：batch_id、protocol_version_id、protocol_digest、selected_observation_ids、missing_replicates、trigger_kind、canonical_input、input_digest、frozen_at；batch_id 唯一且不可更新。
7. InspectionConclusion：id、batch_id、protocol_digest、input_digest、total_numerator、total_denominator、germination_rate_scaled、replicate_rates、dispersion_scaled、retest_required、retest_reasons、final_grade、rounding_trace、created_at；batch_id 唯一且不可变。
8. OutboxEvent：id、aggregate_id、event_type、payload_digest、payload、created_at、published_at、attempt_count；aggregate_id 与 event_type 唯一，发布成功以条件更新 published_at。

## 公开接口

1. POST /v1/protocols：登记新规程版本；返回规程 ID、版本和摘要，非法规程返回 422 与稳定错误码。
2. POST /v1/batches：创建批次；GET /v1/batches/{id}：返回状态、批次版本、到齐及缺失重复组摘要、截止信息和可执行动作。
3. PUT /v1/batches/{id}/replicates/{replicate}/observations：提交或修订观测；请求头 Idempotency-Key，正文包含 expected_batch_version、expected_observation_version、观察日次、五类计数和可选修订原因。
4. GET /v1/batches/{id}/observations：返回各重复组当前版本；GET /v1/batches/{id}/observations/history：按重复组和版本稳定排序返回完整历史。
5. POST /v1/batches/{id}/evaluate-deadline：使用服务时钟显式执行截止汇聚，便于定时任务和确定性测试；POST /v1/batches/{id}/transitions：执行退回、冻结或作废命令。
6. POST /v1/batches/{id}/grade：对已冻结批次执行判级，幂等返回既有结论；GET /v1/batches/{id}/conclusion：返回不可变结论、输入摘要、计算明细和发布状态。
7. 内部 Store 接口暴露事务、条件更新、追加观测、冻结快照、结论和发件箱操作；Clock 接口仅暴露 Now；Publisher 接口接收稳定事件 ID，测试可分别使用 SQLite 临时库、FakeClock 和 RecordingPublisher。
8. 所有错误响应采用 {code,message,details}，并稳定映射：校验错误 422、权限错误 403、状态或版本冲突 409、缺失资源 404、持久化忙或事务冲突 503；列表和摘要字段固定排序以支持公开测试。

## 失败边界

1. HTTP 边界在进入领域层前校验 JSON、必填字段、整数范围、幂等键和身份；格式错误不会开启写事务。
2. 领域事务将幂等记录、观测追加、批次版本条件更新、汇聚迁移和审计写入视为一个原子单元；任一约束或持久化错误导致整体回滚。
3. SQLite 配置外键、忙等待和 WAL，并把唯一约束、锁竞争及条件更新失败翻译为稳定错误码；不向调用者暴露数据库错误文本。
4. 冻结、判级与发件箱写入分别在明确事务内完成；判级计算失败不写结论，结论已写但发布进程崩溃时由未发布发件箱记录在重启后恢复。
5. 发布器可重复读取未发布事件，但使用稳定事件 ID 调用下游并以条件更新确认；确认失败保留事件供下次重试，已确认事件不再发送。
6. 启动时先执行幂等迁移并校验已有规程、冻结快照和结论摘要；数据库不可用或数据完整性校验失败时服务拒绝就绪，不以内存空状态继续运行。

## 验收标准

1. 仓库可从零执行 go test ./... 和 go build ./...，生产实现包含至少 20 个有实际职责的 Go 文件、约 2000—3000 行有效生产代码及至少 4 个领域或基础设施包，并提供 go.mod 与支持 linux/amd64、linux/arm64 的 Docker 构建说明。
2. 规程及舍入规则按版本持久化；批次创建后绑定不可变规程摘要，固定输入在多次运行中得到字节级一致的定点计算结果。
3. 批次只可按规定经历采集中、待复核、已冻结、已判级或作废；全部重复组到齐与伪时钟截止均可推动待复核，所有越权和非法迁移均返回可断言错误。
4. 并发提交在屏障控制下仍满足幂等键、观测版本和批次乐观锁约束：不会静默覆盖、产生双当前版本或重复状态迁移。
5. 样本不守恒、日次非法、幂等键复用、版本冲突、迟到修订、规程缺失、判级未定义和持久化冲突分别产生稳定错误码，失败事务不留下部分数据。
6. 冻结快照包含规程摘要、选中观测版本、缺失重复组与输入摘要；判级仅使用该快照，以整数或定点数计算发芽率、离散度、复检条件和最终等级，并生成不可变结论。
7. 进程在结论事务提交后、发布确认前重启，仍可从真实持久化恢复并完成一次逻辑发布；重复判级、重复命令或再次重启均不新增或改写结论。
8. 公开测试至少分布在 protocol、batch_state、observation_concurrency、grading、recovery 五个测试文件中并包含不少于 12 个用例，统一使用固定规程、固定观测表、FakeClock、临时 SQLite 数据库及并发屏障，禁止依赖真实时间和随机竞态。

## 确定性测试场景

1. Bug 分支 01／样本守恒遗漏：五类计数之和少于或多于规程样本数时必须返回 COUNT_CONSERVATION_FAILED，数据库中无观测版本。
2. Bug 分支 02／观察日越界：提交未在规程 observation_days 中声明的日次，必须确定性拒绝，不能改变批次版本。
3. Bug 分支 03／幂等键载荷漂移：相同键相同载荷重试返回同一资源；相同键不同计数返回 IDEMPOTENCY_KEY_REUSED。
4. Bug 分支 04／并发首提覆盖：两个检验员通过屏障同时提交同一重复组，只有一个成为版本 1，另一方得到 VERSION_CONFLICT，历史中不得出现两个版本 1。
5. Bug 分支 05／陈旧修订成功：以旧 expected_observation_version 修订时必须失败，当前观测和批次版本保持不变。
6. Bug 分支 06／重复推进待复核：最后两个重复组并发提交时，仅产生一条采集中到待复核迁移，两个成功事务均可读取一致最终状态。
7. Bug 分支 07／真实时钟泄漏：FakeClock 截止前一分钟评估保持采集中，推进两分钟后评估进入待复核并准确记录缺失组，不进行 sleep。
8. Bug 分支 08／冻结后迟到写入：冻结后提交新观测或修订均返回 LATE_REVISION，冻结摘要与选中版本不变。
9. Bug 分支 09／浮点边界漂移：使用恰好落在舍入和等级边界两侧的固定计数，验证 half-up、half-even、truncate 及离散度比较得到精确预期值。
10. Bug 分支 10／重启重复发布：模拟结论和发件箱已提交但 published_at 未写入，重新构造服务并运行发布器，RecordingPublisher 只记录一个稳定事件 ID且结论行数仍为一。
11. 补充公开用例：非法状态迁移与无权限冻结分别返回 INVALID_STATE_TRANSITION 和 FORBIDDEN；已判级或作废批次不可再改变。
12. 补充公开用例：规程缺失、等级区间不完整以及 SQLite 条件更新冲突均返回指定错误并验证事务回滚；观测历史和结论 JSON 的集合顺序稳定。

## 组件追踪关系

1. 规程解析器对应 ProtocolVersion、POST /v1/protocols、版本化与定点舍入规则，以及 Bug 分支 02、09 和规程缺失测试。
2. 批次状态机对应 Batch、BatchTransition、批次创建与迁移接口、严格五态约束，以及 Bug 分支 06、07 和非法迁移测试。
3. 观测版本仓对应 ObservationVersion、IdempotencyRecord、观测提交与历史接口、守恒及乐观锁规则，以及 Bug 分支 01、03、04、05、08。
4. 并发汇聚器连接观测提交、截止评估、FakeClock 和条件状态更新，负责组齐或截止进入待复核，对应 Bug 分支 06、07。
5. 判级引擎对应 FrozenSnapshot、InspectionConclusion、冻结与判级接口、定点计算和不可变规则，对应 Bug 分支 08、09。
6. 结果接口对应统一 HTTP 错误、查询接口、OutboxEvent、Publisher 和启动恢复，对应持久化冲突测试及 Bug 分支 10。

## 独特性

该计划专注于育种站发芽纸卷检验这一单一闭环：以重复组观测的追加版本为事实来源，把并发到齐或伪时钟截止收敛为可审计冻结快照，再由版本化农业检验规程生成可恢复发布的不可变判级结论；10 个 Bug 分支均直接落在该闭环的守恒、并发、时间、状态、定点计算或恢复边界上，不引入库存、销售、种质管理等无关子系统。
