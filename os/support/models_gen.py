#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""Write soundtapd's copy of the model table, app/internal/modeltable/table_gen.go, from os/models.json.

    models_gen.py           write the Go file
    models_gen.py --check   exit 1 when the Go file is not what os/models.json gives

`go generate ./internal/modeltable` in app/ runs the first form. soundtapd is built from app/
alone (Buildroot, the install gate), so it cannot read os/models.json at run time: the table
goes into the binary as Go source, and os/tests/build/test_models_table.py holds that source to
this file's output. load() is the table as every Python checker reads it, checked for the
rules the other copies rely on.
"""
import json
import sys
from pathlib import Path

# The model table as json.loads gives it.
Table = dict[str, dict]

ROOT = Path(__file__).resolve().parents[2]
TABLE = ROOT / "os/models.json"
GO_FILE = ROOT / "app/internal/modeltable/table_gen.go"

MODEL_KEYS = {"variant", "module_suffix", "spl", "uboot", "kernel_name", "stock_rootfs_limit",
              "mfg_product", "variant_raw"}
VARIANT_KEYS = {"model", "product", "module_type", "dtb", "kernel", "dts", "codec_script", "detect"}
# An SCM board's variant_raw range: its low and high bound.
VARIANT_RAW_RANGE_LEN = 2


def check_detect(name: str, variant: dict, *, stock_only: bool) -> None:
    """Check how our U-Boot finds the board: SM2 boards by name, SCM boards by count."""
    detect = variant["detect"]
    if detect is None:
        return
    if stock_only:
        msg = f"variant {name}: our U-Boot cannot detect a board it does not boot"
        raise ValueError(msg)
    if variant["module_type"] == "sm2" and set(detect) != {"mfg"}:
        msg = f"variant {name}: an SM2 board is detected by its manufacturing name"
        raise ValueError(msg)
    if variant["module_type"] == "scm" and (set(detect) != {"variant_raw"} or len(detect["variant_raw"]) != VARIANT_RAW_RANGE_LEN):
        msg = f"variant {name}: an SCM board is detected by a variant_raw range"
        raise ValueError(msg)


def check_marks(name: str, variant: dict) -> None:
    """Check the marks of a board nobody ran: preview (ADR 0133) or untested (ADR 0146)."""
    for flag in ("preview", "untested"):
        if not isinstance(variant.get(flag, False), bool):
            msg = f"variant {name}: {flag} {variant[flag]!r} is not true or false"
            raise TypeError(msg)
    if variant.get("preview") and variant.get("untested"):
        msg = f"variant {name}: preview and untested are two different marks"
        raise ValueError(msg)


def stock_name(name: str, variant: dict) -> str:
    """Return what Bose's software calls the board: its own name, or the table's stock_name."""
    return variant.get("stock_name", name)


def dtb_files(name: str, variant: dict) -> list[str]:
    """Return the trees the slot recipes load, in order: the one Bose's slot has, then ours."""
    stock = f"{stock_name(name, variant)}_{variant['module_type']}.dtb"
    return [variant["dtb"]] if stock == variant["dtb"] else [stock, variant["dtb"]]


def load(path: str | Path = TABLE) -> Table:
    """Return the table, after the checks every consumer takes for granted."""
    table = json.loads(Path(path).read_text())
    models, variants = table["models"], table["variants"]
    for name, model in models.items():
        if set(model) != MODEL_KEYS:
            msg = f"model {name}: keys {sorted(model)}, want {sorted(MODEL_KEYS)}"
            raise ValueError(msg)
        own = variants.get(model["variant"])
        if own is None or own["model"] != name or own.get("stock_only"):
            msg = f"model {name}: its variant {model['variant']} is not one of its own"
            raise ValueError(msg)
        for key in ("module_suffix", "spl", "uboot"):
            if model[key] not in variants or variants[model[key]].get("stock_only"):
                msg = f"model {name}: {key} {model[key]} is not a variant SoundTap boots"
                raise ValueError(msg)
    for name, variant in variants.items():
        if set(variant) - {"stock_only", "preview", "untested", "stock_name"} != VARIANT_KEYS:
            msg = f"variant {name}: keys {sorted(variant)}, want {sorted(VARIANT_KEYS)}"
            raise ValueError(msg)
        check_marks(name, variant)
        if variant["model"] not in models:
            msg = f"variant {name}: unknown model {variant['model']}"
            raise ValueError(msg)
        stock_only = bool(variant.get("stock_only"))
        if any((variant[k] is None) != stock_only for k in ("dtb", "kernel", "dts")):
            msg = f"variant {name}: dtb, kernel and dts are null exactly when it is stock_only"
            raise ValueError(msg)
        check_detect(name, variant, stock_only=stock_only)
    for kind in ("spl", "uboot"):
        used = {model[kind] for model in models.values()}
        if used != set(table["boot_images"][kind]):
            msg = f"boot_images.{kind} names {sorted(table['boot_images'][kind])}, the models use {sorted(used)}"
            raise ValueError(msg)
    return table


def suffixes(table: Table) -> list[str]:
    """Return every module suffix a package may carry, in table order."""
    out = []
    for model in table["models"].values():
        for key in ("module_suffix", "spl", "uboot"):
            if model[key] not in out:
                out.append(model[key])
    return out


def go_string(value: str | None) -> str:
    """Return value as a Go string literal, "" for None."""
    return json.dumps(value or "")


def go_source(table: Table) -> str:
    """Return the Go source of soundtapd's copy of the table."""
    spdx = "SPDX-"  # split, so REUSE does not read this file's header in these literals
    lines = [
        f"// {spdx}License-Identifier: GPL-3.0-only",
        f"// {spdx}FileCopyrightText: 2026 SoundTap contributors",
        "",
        "// Code generated by os/support/models_gen.py from os/models.json. DO NOT EDIT.",
        "",
        "package modeltable",
        "",
        "// Models are the speakers MODEL names, in the table's order.",
        "var Models = []Model{",
    ]
    for name, m in table["models"].items():
        lines.append(
            f"\t{{Name: {go_string(name)}, Variant: {go_string(m['variant'])}, "
            f"ModuleSuffix: {go_string(m['module_suffix'])}, SPL: {go_string(m['spl'])}, "
            f"UBoot: {go_string(m['uboot'])}, KernelName: {go_string(m['kernel_name'])}, "
            f"StockRootfsLimit: {m['stock_rootfs_limit']}}},")
    lines += ["}", "", "// Variants are the hardware variants a board may report, in the table's order.",
              "var Variants = []Variant{"]
    for name, v in table["variants"].items():
        lines.append(
            f"\t{{Name: {go_string(name)}, Model: {go_string(v['model'])}, "
            f"Product: {go_string(v['product'])}, ModuleType: {go_string(v['module_type'])}, "
            f"DTB: {go_string(v['dtb'])}, Kernel: {go_string(v['kernel'])}, "
            f"CodecScript: {go_string(v['codec_script'])}, StockName: {go_string(stock_name(name, v))}, StockOnly: {str(bool(v.get('stock_only'))).lower()}, "
            f"Preview: {str(bool(v.get('preview'))).lower()}, "
            f"Untested: {str(bool(v.get('untested'))).lower()}}},")
    lines += ["}", "", "// The largest ubi.img Bose's own installer has streamed to each model.", "const ("]
    width = max(len(name) for name in table["models"])
    for name, m in table["models"].items():
        const = "StockRootfsLimit" + name.upper()
        lines.append(f"\t{const.ljust(len('StockRootfsLimit') + width)} = {m['stock_rootfs_limit']}")
    lines += [")", ""]
    return "\n".join(lines)


def main(argv: list[str]) -> int:
    """Write or check the Go file and return the exit code."""
    want = go_source(load())
    if argv[1:] == ["--check"]:
        if not GO_FILE.exists() or GO_FILE.read_text() != want:
            print(f"{GO_FILE.relative_to(ROOT)} is stale: run `go generate ./internal/modeltable` in app/",
                  file=sys.stderr)
            return 1
        return 0
    if argv[1:]:
        print(__doc__, file=sys.stderr)
        return 2
    GO_FILE.write_text(want)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
