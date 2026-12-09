"""rgeo-pipeline CLI（typer）。"""

from __future__ import annotations

from pathlib import Path
from typing import Annotated

import typer

from rgeo_pipeline import adminfetch, extract, smoke

app = typer.Typer(
    help="rgeo 离线数据管道：OSM pbf 抽取 / DataV 行政下载 / 合成冒烟数据。",
    no_args_is_help=True,
)


@app.command()
def run_extract(
    pbf: Annotated[
        Path,
        typer.Option("--pbf", help="OSM pbf 文件路径", exists=True, dir_okay=False),
    ],
    out: Annotated[
        Path,
        typer.Option("--out", help="ndjson 输出目录（Go rgeo:import 的输入）"),
    ] = Path("data/entities"),
) -> None:
    """pbf → ndjson 实体抽取（pois/addrs/streets/aois/interps）。"""
    stats = extract.extract(pbf, out)
    typer.echo(
        "抽取完成: "
        f"POI={stats.pois} 门址={stats.addrs} 街道={stats.streets} "
        f"AOI={stats.aois} 插值段={stats.interps} relations={stats.relations} → {out}"
    )


@app.command()
def fetch_admin_data(
    out: Annotated[
        Path,
        typer.Option("--out", help="GeoJSON 输出目录"),
    ] = Path("data/admin"),
    depth: Annotated[
        int,
        typer.Option("--depth", help="递归深度：0=全国 1=+省 2=+市"),
    ] = 2,
) -> None:
    """下载 DataV 行政区划（GCJ02；需外网，必要时挂代理后运行）。"""
    paths = adminfetch.fetch_admin(out, max_depth=depth)
    typer.echo(f"共保存 {len(paths)} 个 GeoJSON 文件 → {out}")


@app.command()
def make_smoke_data(
    out: Annotated[
        Path,
        typer.Option("--out", help="输出根目录（entities/ + admin/）"),
    ] = Path("data/smoke"),
) -> None:
    """生成合成冒烟数据（WGS84），走通 import→admin→selftest→serve 全链路。"""
    smoke.make_smoke_data(out)
    typer.echo(f"冒烟数据已生成 → {out}")


def main() -> None:
    """入口（pyproject [project.scripts]）。"""
    app()


if __name__ == "__main__":
    main()
