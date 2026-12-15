#!/usr/bin/env python3
"""
抓取 Mikan Project (mikanani.me) Classic 列表页的种子标题。

支持两种数据源（内容完全一致，每页均为 100 条）：
  - rss  (默认): https://mikanani.me/RSS/Classic/{page}  (~96 KB XML，更快、更稳)
  - html       : https://mikanani.me/Home/Classic/{page} (~470 KB HTML)

用法示例：
  python3 scripts/fetch_mikan_titles.py --pages 100 --output testdata/mikan_titles.txt
  python3 scripts/fetch_mikan_titles.py --pages 100 --format json --output testdata/mikan_titles.json
  python3 scripts/fetch_mikan_titles.py --mode html --start 1 --pages 10 --output testdata/mikan_titles.txt
"""

from __future__ import annotations

import argparse
import concurrent.futures
import html
import json
import re
import sys
import time
import urllib.error
import urllib.request
import xml.etree.ElementTree as ET
from pathlib import Path

BASE_URLS = {
    "rss": "https://mikanani.me/RSS/Classic/{page}",
    "html": "https://mikanani.me/Home/Classic/{page}",
}

HEADERS = {
    "User-Agent": (
        "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) "
        "AppleWebKit/537.36 (KHTML, like Gecko) "
        "Chrome/131.0.0.0 Safari/537.36"
    ),
    "Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8",
}

EPISODE_LINK_RE = re.compile(
    r'<a\s+href="/Home/Episode/[a-f0-9]+"[^>]*class="magnet-link-wrap"[^>]*>(.*?)</a>',
    re.S,
)


def parse_rss_titles(data: bytes) -> list[str]:
    root = ET.fromstring(data)
    titles: list[str] = []
    for item in root.findall(".//item"):
        title = item.findtext("title")
        if title:
            title = title.strip()
            if title:
                titles.append(title)
    return titles


def parse_html_titles(data: bytes) -> list[str]:
    text = data.decode("utf-8", errors="replace")
    titles: list[str] = []
    for raw in EPISODE_LINK_RE.findall(text):
        title = html.unescape(raw).strip()
        if title:
            titles.append(title)
    return titles


def fetch_page(
    page: int,
    mode: str,
    timeout: float,
    retries: int,
    delay: float,
) -> tuple[int, list[str]]:
    url = BASE_URLS[mode].format(page=page)
    last_err: Exception | None = None

    for attempt in range(1, retries + 1):
        try:
            req = urllib.request.Request(url, headers=HEADERS)
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                data = resp.read()
            titles = parse_rss_titles(data) if mode == "rss" else parse_html_titles(data)
            if delay > 0:
                time.sleep(delay)
            return page, titles
        except (urllib.error.URLError, TimeoutError, ET.ParseError, OSError) as err:
            last_err = err
            if attempt < retries:
                backoff = min(2.0 ** attempt, 15.0)
                print(
                    f"[warn] page {page} attempt {attempt}/{retries} failed: {err}; "
                    f"retrying in {backoff:.1f}s...",
                    file=sys.stderr,
                )
                time.sleep(backoff)

    raise RuntimeError(f"page {page} failed after {retries} attempts: {last_err}")


def load_cache(cache_path: Path) -> dict[int, list[str]]:
    cached: dict[int, list[str]] = {}
    if not cache_path.exists():
        return cached
    with cache_path.open("r", encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            obj = json.loads(line)
            cached[int(obj["page"])] = list(obj["titles"])
    return cached


def append_cache(cache_path: Path, page: int, titles: list[str]) -> None:
    cache_path.parent.mkdir(parents=True, exist_ok=True)
    with cache_path.open("a", encoding="utf-8") as f:
        f.write(json.dumps({"page": page, "titles": titles}, ensure_ascii=False) + "\n")


def write_output(
    output_path: Path,
    fmt: str,
    pages_data: dict[int, list[str]],
    start: int,
    end: int,
    dedupe: bool,
) -> tuple[int, int]:
    all_titles: list[str] = []
    seen: set[str] = set()
    total_raw = 0

    for page in range(start, end + 1):
        for title in pages_data.get(page, []):
            total_raw += 1
            if dedupe:
                if title in seen:
                    continue
                seen.add(title)
            all_titles.append(title)

    output_path.parent.mkdir(parents=True, exist_ok=True)
    if fmt == "txt":
        output_path.write_text("\n".join(all_titles) + ("\n" if all_titles else ""), encoding="utf-8")
    elif fmt == "json":
        output_path.write_text(json.dumps(all_titles, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    elif fmt == "jsonl":
        with output_path.open("w", encoding="utf-8") as f:
            for title in all_titles:
                f.write(json.dumps({"title": title}, ensure_ascii=False) + "\n")
    else:
        raise ValueError(f"Unsupported format: {fmt}")

    return total_raw, len(all_titles)


def main() -> int:
    parser = argparse.ArgumentParser(description="抓取 Mikanani Classic 列表页种子标题")
    parser.add_argument("--mode", choices=["rss", "html"], default="rss", help="数据源模式 (默认: rss)")
    parser.add_argument("--start", type=int, default=1, help="起始页码 (默认: 1)")
    parser.add_argument("--pages", type=int, default=100, help="抓取页数 (默认: 100)")
    parser.add_argument(
        "--output",
        type=Path,
        default=Path("testdata/mikan_titles.txt"),
        help="输出文件路径 (默认: testdata/mikan_titles.txt)",
    )
    parser.add_argument(
        "--format",
        dest="fmt",
        choices=["txt", "json", "jsonl"],
        default="txt",
        help="输出格式: txt (每行一条) / json / jsonl (默认: txt)",
    )
    parser.add_argument("--workers", type=int, default=3, help="并发数 (默认: 3，避免触发限流)")
    parser.add_argument("--delay", type=float, default=0.5, help="每请求间隔秒数 (默认: 0.5)")
    parser.add_argument("--timeout", type=float, default=30.0, help="单次请求超时秒数 (默认: 30)")
    parser.add_argument("--retries", type=int, default=3, help="失败重试次数 (默认: 3)")
    parser.add_argument("--no-dedupe", action="store_true", help="不去重，保留跨页重复标题")
    parser.add_argument("--no-resume", action="store_true", help="忽略断点续传缓存，重新抓取")
    parser.add_argument("--keep-cache", action="store_true", help="抓取完成后保留断点续传缓存文件")
    args = parser.parse_args()

    if args.start < 1 or args.pages < 1:
        parser.error("--start 和 --pages 必须 >= 1")

    end = args.start + args.pages - 1
    cache_path = args.output.with_suffix(args.output.suffix + ".cache.jsonl")

    pages_data: dict[int, list[str]] = {}
    if args.no_resume:
        if cache_path.exists():
            cache_path.unlink()
    else:
        pages_data = load_cache(cache_path)
        if pages_data:
            print(f"[info] 从缓存恢复 {len(pages_data)} 页数据: {cache_path}")

    pending = [p for p in range(args.start, end + 1) if p not in pages_data]
    print(
        f"[info] 模式={args.mode} 页码={args.start}..{end} (共 {args.pages} 页, 待抓 {len(pending)} 页) "
        f"并发={args.workers}"
    )

    t0 = time.monotonic()
    failed: list[tuple[int, str]] = []
    done_count = len(pages_data)

    if pending:
        with concurrent.futures.ThreadPoolExecutor(max_workers=max(1, args.workers)) as pool:
            future_map = {
                pool.submit(fetch_page, p, args.mode, args.timeout, args.retries, args.delay): p
                for p in pending
            }
            for fut in concurrent.futures.as_completed(future_map):
                page = future_map[fut]
                try:
                    p, titles = fut.result()
                    pages_data[p] = titles
                    append_cache(cache_path, p, titles)
                    done_count += 1
                    elapsed = time.monotonic() - t0
                    print(
                        f"[{done_count}/{args.pages}] page {p:>3d}: {len(titles):>3d} titles "
                        f"({elapsed:.1f}s)"
                    )
                except Exception as err:
                    failed.append((page, str(err)))
                    print(f"[error] page {page}: {err}", file=sys.stderr)

    total_raw, total_written = write_output(
        args.output,
        args.fmt,
        pages_data,
        args.start,
        end,
        dedupe=not args.no_dedupe,
    )
    elapsed = time.monotonic() - t0
    print(
        f"[done] 写入 {args.output} ({args.fmt}): 共 {total_written} 条"
        f"（原始 {total_raw} 条，去重 {total_raw - total_written} 条），耗时 {elapsed:.1f}s"
    )

    if failed:
        print(f"[warn] 有 {len(failed)} 页抓取失败，可重新运行脚本自动断点续传：", file=sys.stderr)
        for p, msg in sorted(failed):
            print(f"  - page {p}: {msg}", file=sys.stderr)
        return 1

    if not args.keep_cache and cache_path.exists():
        cache_path.unlink()

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
