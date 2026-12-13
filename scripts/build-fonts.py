#!/usr/bin/env python3
"""自架字型：從 Fontsource（npm 套件，字型本身是 OFL-1.1）取出 woff2，
複製進 web/static/fonts/，並產生 web/static/css/fonts.css。

產出兩個 CSS：fonts.css（西文與字型堆疊，擋渲染）、fonts-cjk.css（中文切片宣告，不擋渲染）。

用法（在專案根目錄）：
    python3 scripts/build-fonts.py                # 用 npm 裝到暫存目錄再處理（需要網路與 node）
    python3 scripts/build-fonts.py --from DIR     # DIR 是已經 npm install 過的資料夾（有 node_modules）

為什麼用 Fontsource 而不是自己 subset：
  中文字型一整支好幾 MB。Fontsource（與 Google Fonts 相同）已經依字頻切成約 100 個小檔，
  每個檔用 unicode-range 宣告涵蓋哪些字。瀏覽器只會下載「這一頁用到的字」所在的那幾個檔，
  所以文章裡出現冷僻字也不會缺字，而且不用自己維護字表。

只放會用到的：
  - 標題  Newsreader（西文）            latin + latin-ext
  - 內文  Hanken Grotesk（西文）        latin + latin-ext
  - 中文  Noto Sans TC（內文）          全部切片，可變字重
  - 中文  LXGW WenKai TC（標題）        全部切片，只有 400（--w-title 是 500，瀏覽器取最近的）
  - 程式碼 IBM Plex Mono                latin + latin-ext，400 與 500
  斜體不放：這個站的 <em> 設成 font-style: normal，程式碼註解的斜體交給瀏覽器模擬。
"""
import argparse
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
FONT_DIR = ROOT / "web" / "static" / "fonts"
CSS_OUT = ROOT / "web" / "static" / "css" / "fonts.css"          # 西文 + 字型堆疊，很小，會擋住渲染
CJK_OUT = ROOT / "web" / "static" / "css" / "fonts-cjk.css"      # 中文切片宣告，約 220KB，不擋渲染（見 base.gohtml）

# 釘住版本：字型檔的內容才不會在哪天重跑腳本時悄悄變掉
PACKAGES = {
    "@fontsource-variable/newsreader": "5.3.1",
    "@fontsource-variable/hanken-grotesk": "5.3.1",
    "@fontsource/ibm-plex-mono": "5.3.2",
    "@fontsource-variable/noto-sans-tc": "5.3.2",
    "@fontsource/lxgw-wenkai-tc": "5.3.2",
}

# (套件, css 檔, 要保留的檔名正規式, CSS 裡的字型名稱, 輸出到哪個 css)
SOURCES = [
    ("@fontsource-variable/newsreader", "opsz.css", r"^newsreader-(latin|latin-ext)-opsz-normal$", "Newsreader", "latin"),
    ("@fontsource-variable/hanken-grotesk", "wght.css", r"^hanken-grotesk-(latin|latin-ext)-wght-normal$", "Hanken Grotesk", "latin"),
    ("@fontsource/ibm-plex-mono", "400.css", r"^ibm-plex-mono-(latin|latin-ext)-400-normal$", "IBM Plex Mono", "latin"),
    ("@fontsource/ibm-plex-mono", "500.css", r"^ibm-plex-mono-(latin|latin-ext)-500-normal$", "IBM Plex Mono", "latin"),
    ("@fontsource-variable/noto-sans-tc", "wght.css", r"^noto-sans-tc-\d+-wght-normal$", "Noto Sans TC", "cjk"),
    ("@fontsource/lxgw-wenkai-tc", "400.css", r"^lxgw-wenkai-tc-\d+-400-normal$", "LXGW WenKai TC", "cjk"),
]

HEADER = """/* ─────────────────────────────────────────────────────────────
   字型（自架）。這個檔由 scripts/build-fonts.py 產生，不要手改；要改字型就改腳本再重跑。
   ─────────────────────────────────────────────────────────────
   標題  Newsreader（西文襯線），中文接霞鶩文楷（LXGW WenKai TC）、再接系統的宋體
   內文  Hanken Grotesk（西文黑體），中文接思源黑體（Noto Sans TC）
   程式碼 IBM Plex Mono

   檔案在 /static/fonts/，授權文字在 /static/fonts/LICENSES/（皆為 SIL OFL 1.1）。
   中文字型被切成約 100 個小檔，用 unicode-range 宣告各自涵蓋的字，
   瀏覽器只下載這一頁實際用到的字所在的那幾個。

   ⚠️ 字型堆疊的順序規則（踩過一次，寫下來）
   ─────────────────────────────────────────
   瀏覽器是「逐字」往後找字型的。所以整串的順序必須是：

       只有西文的字型  →  中文字型  →  通用字族

   不能把 sans-serif、serif、-apple-system 夾在中間——這些在 macOS 上
   「都涵蓋中文」，中文字碰到它們就被蘋方接走，後面指定的字體永遠輪不到。
   ───────────────────────────────────────────────────────────── */

:root {
  --f-title: 'Newsreader', 'LXGW WenKai TC', 'Noto Serif TC', 'Songti TC', Georgia, serif;
  --f-body:  'Hanken Grotesk', 'Noto Sans TC', 'PingFang TC', 'Microsoft JhengHei', system-ui, sans-serif;
  --f-mono:  'IBM Plex Mono', 'Noto Sans TC', 'PingFang TC', ui-monospace, Menlo, Consolas, monospace;
}
"""

CJK_HEADER = """/* 中文字型切片宣告（Noto Sans TC、LXGW WenKai TC）。由 scripts/build-fonts.py 產生，不要手改。
   檔案很大（約 220KB），所以 base.gohtml 用不擋渲染的方式載入：先用後備字型把文字畫出來，
   這個檔到了再換成對的字型（font-display: swap，本來就會換一次）。 */
"""

FACE = re.compile(r"/\*\s*(?P<name>[^*]+?)\s*\*/\s*@font-face\s*\{(?P<body>.*?)\}", re.S)


def npm_install(dest: Path) -> None:
    (dest / "package.json").write_text('{"name":"fonts","private":true}')
    specs = [f"{name}@{ver}" for name, ver in PACKAGES.items()]
    subprocess.run(["npm", "install", "--no-audit", "--no-fund", *specs], cwd=dest, check=True)


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--from", dest="src", help="已經 npm install 過的資料夾")
    args = ap.parse_args()

    tmp = None
    if args.src:
        base = Path(args.src)
    else:
        tmp = tempfile.TemporaryDirectory()
        base = Path(tmp.name)
        npm_install(base)
    modules = base / "node_modules"

    if FONT_DIR.exists():
        for f in FONT_DIR.glob("*.woff2"):
            f.unlink()
    FONT_DIR.mkdir(parents=True, exist_ok=True)

    out = {"latin": [HEADER], "cjk": [CJK_HEADER]}
    copied: set[str] = set()
    for pkg, css_name, keep, family, target in SOURCES:
        pkg_dir = modules / pkg
        css = (pkg_dir / css_name).read_text(encoding="utf-8")
        blocks = []
        for m in FACE.finditer(css):
            # 中文字型的註解寫成 noto-sans-tc-[12]-wght-normal（切片編號在方括號裡），先拿掉方括號
            name = m["name"].replace("[", "").replace("]", "")
            if not re.match(keep, name):
                continue
            body = m["body"]
            # src 只留 woff2（fontsource 的非可變字型多給一份 woff 後備，現代瀏覽器都吃 woff2）
            src = re.search(r"url\(\./files/([^)]+\.woff2)\)\s*format\('([^']+)'\)", body)
            if not src:
                raise SystemExit(f"{pkg}/{css_name} 的 {name} 找不到 woff2")
            filename, fmt = src.groups()
            shutil.copy2(pkg_dir / "files" / filename, FONT_DIR / filename)
            copied.add(filename)
            body = re.sub(r"font-family:[^;]+;", f"font-family: '{family}';", body)
            body = re.sub(r"src:[^;]+;", f"src: url(../fonts/{filename}) format('{fmt}');", body)
            blocks.append(f"/* {name} */\n@font-face {{{body.rstrip()}\n}}\n")
        if not blocks:
            raise SystemExit(f"{pkg}/{css_name} 沒有符合 {keep} 的字型")
        out[target].append(f"\n/* ── {family}（{pkg}@{PACKAGES[pkg]}）── */\n")
        out[target].extend(blocks)

        lic = modules / pkg / "LICENSE"
        lic_dir = FONT_DIR / "LICENSES"
        lic_dir.mkdir(exist_ok=True)
        shutil.copy2(lic, lic_dir / (pkg.split("/")[-1] + ".txt"))

    CSS_OUT.write_text("".join(out["latin"]), encoding="utf-8")
    CJK_OUT.write_text("".join(out["cjk"]), encoding="utf-8")
    total = sum((FONT_DIR / f).stat().st_size for f in copied)
    print(f"{len(copied)} 個 woff2，共 {total / 1048576:.2f} MB；{CSS_OUT.name} {CSS_OUT.stat().st_size / 1024:.0f} KB、{CJK_OUT.name} {CJK_OUT.stat().st_size / 1024:.0f} KB")
    if tmp:
        tmp.cleanup()
    return 0


if __name__ == "__main__":
    sys.exit(main())
