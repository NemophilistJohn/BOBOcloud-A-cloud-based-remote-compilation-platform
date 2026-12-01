# 资源治理实测证据

本目录保存中英文 README 图表使用的摘要数据。CSV 保留可复核的测量值，Python 绘图脚本可以重新生成两张 PNG。

## 本轮更新

### 3.2.0 准入与 CPU 记账

- 废除的 Docker 总数上限不再参与准入。Docker 启动并发和每种镜像的空闲池仍然有界，用来控制冷启动压力和缓存增长。
- CPU 需求作为可共享的需求信号记录，不再把每个容器的 CPU 配额当作排他的长期占用。实际可运行的任务仍受 Docker 和进程 CPU 上限约束。
- 内存、PID、临时字节、inode、设备和槽位继续在同一笔原子租约中记账。进程、容器、挂载和清理完成前，租约不会释放。
- 准入同时考虑工作负载权重、owner/project 公平、项目内 FIFO、按资源适配选择、取消、超时和 aging。

### 3.2.1 自适应内存

控制器采用保守且可选的策略。只有管理员提供并通过校验的 cgroup v2 workload parent 时才启用。每个 Docker 工作负载先按照 `memory.max` 硬上限准入；父组允许时，再为叶子 cgroup 设置 `memory.high` 和 `memory.max`。预测器使用不透明的项目/入口哈希键、有界近期记录、内核峰值和事件计数，历史保留七天。

连续成功且稳定的运行会先逐步下探软线，再在保留余量的前提下分步降低后续硬预留。失败或未知观测会打断置信度。叶子 OOM 后立即恢复配置硬上限，根据实测尾部上调软线，并要求重新积累成功样本后才允许再次下调。这是反向纠错机制，不能承诺通过采样消除瞬时尖峰风险。

常用服务器 `81.70.51.43` 当前运行 3.2.1，但管理员尚未配置所需的父 slice，因此自适应 `memory.high`/`memory.max` 学习按设计关闭，使用静态回退。原子准入和共享 CPU 治理仍然生效。cgroup 实验使用的是已经配置并验证父组的测试机。

## 实测提升

仓库没有可用于严格对照的服务端 3.1 基线。可复核的历史服务端源码是 3.0.2，准入 A/B 实验比较的是 3.0.2 与 3.2.0。桌面端源码版本是 3.1.0，但不能把这个客户端版本当作旧服务端版本。

在同一台约 2 核、4 GiB 的测试环境中：

| 场景 | 3.0.2 | 3.2.0 | 观测变化 |
| --- | ---: | ---: | --- |
| 4 个 LSP + 4 个 Python 运行 | 0/12 | 12/12 | 本组样本中的队列超时消失 |
| 3 个 LSP + 1 个 Python 运行 | 0/3 | 3/3 | 本组样本中的队列超时消失 |
| 4 个 C++ 并行运行 | 12/12，中位数 10.38 秒 | 12/12，中位数 7.53 秒 | 成功运行中位数降低 27.5% |
| 单个 C++ 运行 | 3/3，中位数 5.55 秒 | 3/3，中位数 3.99 秒 | 成功运行中位数降低 28.1% |
| 2 个 LSP + 2 个 Python，预计预留 128 MB | 无对应旧版样本 | 6/6，中位数 5.09 秒 | 明确较小的准入需求可以完成 |

每组场景重复三次。结果说明的是当前主机和负载形状，不是消除硬件差异后的基准。1 GiB 场景在沿用 384 MiB 预计预留时仍然全部超时，把预计预留降到 128 MB 后才完成，说明工作负载画像必须如实表达需求。

独立的 3.2.1 反向纠错实验使用 63 个全新的 Docker cgroup，完成 62 次并故意触发 1 次 OOM。稳定的 90.46 MB 峰值让学习到的硬预留从 512 MiB 分步降到约 129.4 MiB，服务重启后仍然保留；故意申请 400 MiB 触发 OOM 后，硬上限立即恢复到 512 MiB。同一任务重试在恢复上限下达到 426.6 MiB 峰值并成功。这组数据证明了恢复行为和空闲预留下降，不代表可以承受任意突发峰值。

![BOBOCLOUD 资源治理实测证据](resource-governance-zh-CN.png)

重新生成图表：

```powershell
python docs/resource-governance/plot_benchmarks.py
```

## 文件说明

- [`benchmark-data.csv`](benchmark-data.csv) 是上方准入对照图使用的紧凑数据。
- [`policy-comparison.csv`](policy-comparison.csv) 是右下角 42 个任务 cgroup 策略对照使用的数据。
- [`memory-learning.csv`](memory-learning.csv) 是反向纠错关键节点数据。
- [`backend-ab-summary.csv`](backend-ab-summary.csv) 保存完整的分组 A/B 摘要，包括 LSP 补全和失败记录。
- [`reverse-correction.csv`](reverse-correction.csv) 保存 63 次自适应运行的逐 cgroup 内核摘要。
- [`resource-governance-en.png`](resource-governance-en.png) 与 [`resource-governance-zh-CN.png`](resource-governance-zh-CN.png) 是生成的中英文图表。

完整请求和事件轨迹仍保存在本机实验归档 `output/backend-ab-20261201/` 与 `output/reverse-v321/`。这些轨迹含高基数会话和 cgroup 标识，因此不复制进仓库。

