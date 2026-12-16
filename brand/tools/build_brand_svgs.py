#!/usr/bin/env python3
"""Build outlined OpenMailX wordmark and lockups from the bundled Manrope source."""

from __future__ import annotations

import tempfile
from pathlib import Path

import uharfbuzz as hb
from fontTools.pens.boundsPen import BoundsPen
from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont


ROOT = Path(__file__).resolve().parents[1]
FONT_PATH = ROOT / "source" / "Manrope-Variable.ttf"
BRAND_BLUE = "#2563D9"
BRAND_INK = "#171B21"
WORD = "OpenMailX"
WEIGHT = 700
TRACKING_PX = -0.8

SYMBOL_PATH = (
    "M44 74C44 63 51 56 61 56C64 56 67 57 70 58.3L117 85.4"
    "C121 87.7 135 87.7 139 85.4L186 58.3C189 57 192 56 195 56"
    "C205 56 212 63 212 74V170C212 193 194 210 170 210H86"
    "C62 210 44 193 44 170Z "
    "M78 110C72 105 64 112 70 119L113 153C123 162 133 162 143 153"
    "L186 119C192 112 184 105 178 110L139 143C131 150 125 150 117 143Z"
)


def load_shaping_font() -> tuple[TTFont, hb.Font, str]:
    source = TTFont(FONT_PATH)
    static = instantiateVariableFont(source, {"wght": WEIGHT}, inplace=False)
    tmp = tempfile.NamedTemporaryFile(suffix=".ttf", delete=False)
    tmp.close()
    static.save(tmp.name)
    face = hb.Face(hb.Blob.from_file_path(tmp.name))
    return static, hb.Font(face), tmp.name


def shaped_glyphs(font: TTFont, hb_font: hb.Font, size: float) -> tuple[list[tuple[str, float, float]], float]:
    buffer = hb.Buffer()
    buffer.add_str(WORD)
    buffer.guess_segment_properties()
    hb.shape(hb_font, buffer, {})

    scale = size / font["head"].unitsPerEm
    order = font.getGlyphOrder()
    cursor = 0.0
    entries: list[tuple[str, float, float]] = []
    for info, pos in zip(buffer.glyph_infos, buffer.glyph_positions):
        entries.append((order[info.codepoint], cursor + pos.x_offset * scale, -pos.y_offset * scale))
        cursor += pos.x_advance * scale + TRACKING_PX
    return entries, scale


def draw_wordmark(
    glyph_set,
    entries: list[tuple[str, float, float]],
    scale: float,
    origin_x: float,
    baseline_y: float,
) -> tuple[str, tuple[float, float, float, float]]:
    svg_pen = SVGPathPen(glyph_set)
    bounds_pen = BoundsPen(glyph_set)
    for name, glyph_x, glyph_y in entries:
        matrix = (scale, 0, 0, -scale, origin_x + glyph_x, baseline_y + glyph_y)
        glyph_set[name].draw(TransformPen(svg_pen, matrix))
        glyph_set[name].draw(TransformPen(bounds_pen, matrix))
    assert bounds_pen.bounds is not None
    return svg_pen.getCommands(), bounds_pen.bounds


def centered_wordmark(
    glyph_set,
    entries: list[tuple[str, float, float]],
    scale: float,
    center_x: float,
    center_y: float,
) -> tuple[str, tuple[float, float, float, float]]:
    _, bounds = draw_wordmark(glyph_set, entries, scale, 0, 0)
    origin_x = center_x - (bounds[0] + bounds[2]) / 2
    baseline_y = center_y - (bounds[1] + bounds[3]) / 2
    return draw_wordmark(glyph_set, entries, scale, origin_x, baseline_y)


def svg_document(width: int, height: int, title: str, body: str) -> str:
    return (
        f'<svg xmlns="http://www.w3.org/2000/svg" width="{width}" height="{height}" '
        f'viewBox="0 0 {width} {height}" role="img" aria-labelledby="openmailx-title">\n'
        f'  <title id="openmailx-title">{title}</title>\n'
        f"{body}\n"
        "</svg>\n"
    )


def symbol_group(transform: str) -> str:
    return (
        f'  <g id="symbol" fill="{BRAND_BLUE}" transform="{transform}">\n'
        f'    <path fill-rule="evenodd" d="{SYMBOL_PATH}"/>\n'
        "  </g>"
    )


def wordmark_group(path_data: str, transform: str | None = None) -> str:
    transform_attr = f' transform="{transform}"' if transform else ""
    return (
        f'  <g id="wordmark" fill="{BRAND_INK}"{transform_attr}>\n'
        f'    <path d="{path_data}"/>\n'
        "  </g>"
    )


def main() -> None:
    font, hb_font, temp_path = load_shaping_font()
    glyph_set = font.getGlyphSet()
    try:
        # Wordmark-only master: 256 high, with 28 units of optical inset on both sides.
        entries, scale = shaped_glyphs(font, hb_font, 132)
        _, word_bounds = centered_wordmark(glyph_set, entries, scale, 0, 0)
        wordmark_width = int(-(-round(word_bounds[2] - word_bounds[0] + 56) // 8) * 8)
        word_path, _ = centered_wordmark(glyph_set, entries, scale, wordmark_width / 2, 128)
        (ROOT / "openmailx-wordmark.svg").write_text(
            svg_document(wordmark_width, 256, "OpenMailX wordmark", wordmark_group(word_path)),
            encoding="utf-8",
        )

        # Horizontal lockup: symbol 28..214, wordmark visible bounds about 255..907.
        _, relative = draw_wordmark(glyph_set, entries, scale, 0, 0)
        origin_x = 255 - relative[0]
        horizontal_path, horizontal_bounds = draw_wordmark(glyph_set, entries, scale, origin_x, 160.7)
        horizontal_width = int(-(-round(horizontal_bounds[2] + 22) // 8) * 8)
        horizontal = "\n".join(
            [
                symbol_group("translate(-20.71 -19.25) scale(1.1071)"),
                wordmark_group(horizontal_path),
            ]
        )
        (ROOT / "openmailx-horizontal.svg").write_text(
            svg_document(horizontal_width, 256, "OpenMailX horizontal logo", horizontal),
            encoding="utf-8",
        )

        # Stacked lockup: both elements centred on the same 704-unit axis.
        small_entries, small_scale = shaped_glyphs(font, hb_font, 102)
        stacked_path, _ = centered_wordmark(glyph_set, small_entries, small_scale, 352, 195)
        stacked = "\n".join(
            [
                symbol_group("translate(252.16 -29.68) scale(0.78)"),
                wordmark_group(stacked_path),
            ]
        )
        (ROOT / "openmailx-stacked.svg").write_text(
            svg_document(704, 256, "OpenMailX stacked logo", stacked),
            encoding="utf-8",
        )
    finally:
        Path(temp_path).unlink(missing_ok=True)


if __name__ == "__main__":
    main()
