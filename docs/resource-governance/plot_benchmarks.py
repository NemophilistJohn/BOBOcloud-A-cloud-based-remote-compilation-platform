"""Render the README benchmark figures from the tracked CSV summaries."""

from pathlib import Path
import csv

import matplotlib.pyplot as plt
import numpy as np


ROOT = Path(__file__).parent


def load_rows(name):
    with (ROOT / name).open(encoding="utf-8", newline="") as source:
        return list(csv.DictReader(source))


def render(language):
    zh = language == "zh"
    labels = [
        "C++ x1" if not zh else "C++ ×1",
        "LSP4 + Py4" if not zh else "LSP4 + Python4",
        "C++ x4" if not zh else "C++ ×4",
        "LSP3 + Py1" if not zh else "LSP3 + Python1",
    ]
    scenarios = ["one_cpp", "four_lsp_four_python", "four_cpp", "three_lsp_one_python"]
    rows = load_rows("benchmark-data.csv")
    grouped = {}
    for row in rows:
        if row["scenario"] in scenarios and row["comparison"] in {"baseline", "governance"}:
            grouped[(row["comparison"], row["scenario"])] = row

    plt.rcParams.update({
        "font.size": 10,
        "axes.titleweight": "bold",
        "font.family": "sans-serif",
        "font.sans-serif": ["Microsoft YaHei", "DejaVu Sans"],
    })
    fig, axes = plt.subplots(2, 2, figsize=(13, 8), constrained_layout=True)
    fig.patch.set_facecolor("#f7f8fa")
    colors = {"baseline": "#8b9bb4", "governance": "#087f8c"}
    comparison_labels = {
        "baseline": "3.0.2 baseline" if not zh else "3.0.2 基线",
        "governance": "3.2.0 governance" if not zh else "3.2.0 治理版",
    }

    x = np.arange(len(scenarios))
    width = 0.34
    ax = axes[0, 0]
    for index, comparison in enumerate(("baseline", "governance")):
        values = [100 * int(grouped[(comparison, scenario)]["success"]) / int(grouped[(comparison, scenario)]["attempts"]) for scenario in scenarios]
        ax.bar(x + (index - 0.5) * width, values, width, label=comparison_labels[comparison], color=colors[comparison])
    ax.set_title("Run success rate" if not zh else "运行成功率")
    ax.set_ylabel("Percent" if not zh else "百分比")
    ax.set_ylim(0, 110)
    ax.set_xticks(x, labels)
    ax.set_yticks([0, 25, 50, 75, 100], ["0", "25", "50", "75", "100"])
    ax.grid(axis="y", alpha=0.25)
    ax.legend(frameon=False, title="Server" if not zh else "服务端")

    ax = axes[0, 1]
    for index, comparison in enumerate(("baseline", "governance")):
        values = [float(grouped[(comparison, scenario)]["median_ms"] or 0) / 1000 for scenario in scenarios]
        bars = ax.bar(x + (index - 0.5) * width, values, width, label=comparison_labels[comparison], color=colors[comparison])
        for bar, scenario in zip(bars, scenarios):
            if not grouped[(comparison, scenario)]["median_ms"]:
                ax.text(bar.get_x() + bar.get_width() / 2, 0.15, "failed" if not zh else "失败", ha="center", va="bottom", rotation=90, fontsize=8)
    ax.set_title("Median successful run time" if not zh else "成功运行耗时中位数")
    ax.set_ylabel("Seconds" if not zh else "秒")
    ax.set_xticks(x, labels)
    ax.grid(axis="y", alpha=0.25)
    ax.legend(frameon=False, title="Server" if not zh else "服务端")

    memory = load_rows("reverse-correction.csv")
    ax = axes[1, 0]
    runs = [int(row["run"]) for row in memory]
    ax.plot(runs, [int(row["high_bytes"]) / 2**20 for row in memory], marker="o", label="memory.high")
    ax.plot(runs, [int(row["hard_bytes"]) / 2**20 for row in memory], marker="o", label="memory.max")
    ax.plot(runs, [int(row["peak_bytes"]) / 2**20 for row in memory], marker="o", label="峰值" if zh else "Peak")
    ax.set_title("3.2.1 reverse correction" if not zh else "3.2.1 反向纠错")
    ax.set_xlabel("Run" if not zh else "运行序号")
    ax.set_ylabel("MiB")
    ax.grid(alpha=0.25)
    ax.legend(frameon=False)
    ax.annotate("OOM -> ceiling restored" if not zh else "OOM 后恢复配置上限", xy=(63, 512), xytext=(28, 390), arrowprops={"arrowstyle": "->", "color": "#bb3e03"}, color="#bb3e03", fontsize=9)

    ax = axes[1, 1]
    policy_rows = load_rows("policy-comparison.csv")
    policies = ["sampling", "strict", "1.2x bounded"] if not zh else ["采样扩容", "保守双阈值", "1.2 倍有界超配"]
    completed = [sum(int(row["passed"]) for row in policy_rows if row["policy"] == policy) for policy in ("poll", "strict", "bounded")]
    oom = [sum(int(row["oom_kills"]) for row in policy_rows if row["policy"] == policy) for policy in ("poll", "strict", "bounded")]
    x2 = np.arange(3)
    ax.bar(x2, completed, color="#087f8c", label="completed" if not zh else "完成")
    ax.bar(x2, oom, bottom=completed, color="#bb3e03", alpha=0.85, label="OOM kills" if not zh else "OOM kill")
    ax.set_title("Policy comparison: 42 tasks" if not zh else "策略对照：42 个任务")
    ax.set_ylabel("Tasks" if not zh else "任务数")
    ax.set_xticks(x2, policies, rotation=12)
    ax.grid(axis="y", alpha=0.25)
    ax.legend(frameon=False)

    for axis in axes.flat:
        axis.spines[["top", "right"]].set_visible(False)
        axis.set_facecolor("#ffffff")
    fig.suptitle(
        "BOBOCLOUD resource governance evidence" if not zh else "BOBOCLOUD 资源治理实测证据",
        fontsize=16,
        fontweight="bold",
    )
    output = ROOT / ("resource-governance-en.png" if not zh else "resource-governance-zh-CN.png")
    fig.savefig(output, dpi=180, bbox_inches="tight")
    plt.close(fig)


if __name__ == "__main__":
    render("en")
    render("zh")
