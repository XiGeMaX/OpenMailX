export const ASCII_BACKGROUND_PRESETS = [
  {
    id: "rain",
    labelKey: "settings.appearance.background.ascii.presets.rain",
    noteKey: "settings.appearance.background.ascii.presets.rainNote",
    sample: "01 +* #=\n<> 10 []\n..:: # 01",
  },
  {
    id: "wave",
    labelKey: "settings.appearance.background.ascii.presets.wave",
    noteKey: "settings.appearance.background.ascii.presets.waveNote",
    sample: ". .:-=+*#\n:=+**##%+\n-==+*#*:.",
  },
  {
    id: "orbit",
    labelKey: "settings.appearance.background.ascii.presets.orbit",
    noteKey: "settings.appearance.background.ascii.presets.orbitNote",
    sample: ". . + * o\n  + o O * .\n. * + .   o",
  },
  {
    id: "terrain",
    labelKey: "settings.appearance.background.ascii.presets.terrain",
    noteKey: "settings.appearance.background.ascii.presets.terrainNote",
    sample: " .::=+*#\n::==+*#%#\n.::=+*###",
  },
  {
    id: "aurora",
    labelKey: "settings.appearance.background.ascii.presets.aurora",
    noteKey: "settings.appearance.background.ascii.presets.auroraNote",
    sample: "..:=+*##\n-=+*###%=\n.:=**##+.",
  },
  {
    id: "vortex",
    labelKey: "settings.appearance.background.ascii.presets.vortex",
    noteKey: "settings.appearance.background.ascii.presets.vortexNote",
    sample: "@=+:. .\n%#*=-:.\n@%*+=-:",
  },
  {
    id: "pulse",
    labelKey: "settings.appearance.background.ascii.presets.pulse",
    noteKey: "settings.appearance.background.ascii.presets.pulseNote",
    sample: "..:=+**=\n:=+*##*+\n..:=+**=",
  },
  {
    id: "starfield",
    labelKey: "settings.appearance.background.ascii.presets.starfield",
    noteKey: "settings.appearance.background.ascii.presets.starfieldNote",
    sample: ".   *   .\n  +  .  o\n.   @   *",
  },
] as const;

export type AsciiBackgroundPreset = (typeof ASCII_BACKGROUND_PRESETS)[number]["id"];
export const DEFAULT_ASCII_BACKGROUND_PRESET: AsciiBackgroundPreset = "rain";

export function isAsciiBackgroundPreset(
  value: string | null | undefined,
): value is AsciiBackgroundPreset {
  return ASCII_BACKGROUND_PRESETS.some((preset) => preset.id === value);
}

export interface AsciiRgb {
  red: number;
  green: number;
  blue: number;
}

export type AsciiSyncResult = "success" | "error";

export interface AsciiBackgroundDrawOptions {
  syncBlend?: number;
  syncColor?: AsciiRgb;
  syncResult?: AsciiSyncResult;
}

const FALLBACK_ACCENT: AsciiRgb = { red: 106, green: 155, blue: 255 };
const MAX_GRID_CELLS = 4200;
const TAU = Math.PI * 2;
const ASCII_RAMP = " .:-=+*#%@";
const RAIN_GLYPHS = "01<>[]{}/*+#";
const ORBIT_HEAD_GLYPHS = "*+oO#@";
const ORBIT_TRAIL_GLYPHS = ".:+*";
const SYNC_TRANSFER_GLYPHS = "01<>[]{}:*+=#%";
const SYNC_LANE_GLYPHS = ".:-";

function clamp(value: number, minimum: number, maximum: number): number {
  return Math.min(maximum, Math.max(minimum, value));
}

function createRandom(seed: number): () => number {
  let state = seed >>> 0;
  return () => {
    state = (Math.imul(state, 1664525) + 1013904223) >>> 0;
    return state / 4294967296;
  };
}

function mod(value: number, divisor: number): number {
  return ((value % divisor) + divisor) % divisor;
}

export function parseCssColor(value: string): AsciiRgb {
  const functional = value.match(/rgba?\(([^)]+)\)/i);
  if (functional) {
    const channels = functional[1]
      .split(/[\s,/]+/)
      .filter(Boolean)
      .slice(0, 3)
      .map(Number);
    if (channels.length === 3 && channels.every(Number.isFinite)) {
      return {
        red: Math.round(clamp(channels[0], 0, 255)),
        green: Math.round(clamp(channels[1], 0, 255)),
        blue: Math.round(clamp(channels[2], 0, 255)),
      };
    }
  }
  const srgb = value.match(/color\(srgb\s+([\d.]+)\s+([\d.]+)\s+([\d.]+)/i);
  if (srgb) {
    return {
      red: Math.round(clamp(Number(srgb[1]) * 255, 0, 255)),
      green: Math.round(clamp(Number(srgb[2]) * 255, 0, 255)),
      blue: Math.round(clamp(Number(srgb[3]) * 255, 0, 255)),
    };
  }
  const hex = value.trim().match(/^#([0-9a-f]{6})$/i);
  if (hex) {
    return {
      red: Number.parseInt(hex[1].slice(0, 2), 16),
      green: Number.parseInt(hex[1].slice(2, 4), 16),
      blue: Number.parseInt(hex[1].slice(4, 6), 16),
    };
  }
  return FALLBACK_ACCENT;
}

function rgba(color: AsciiRgb, alpha: number): string {
  return `rgba(${color.red}, ${color.green}, ${color.blue}, ${alpha.toFixed(3)})`;
}

interface OrbitParticle {
  centerColumn: number;
  centerRow: number;
  radiusColumns: number;
  radiusRows: number;
  angle: number;
  speed: number;
  glyph: number;
}

interface StarParticle {
  angle: number;
  depth: number;
  speed: number;
  glyph: number;
}

export class AsciiBackgroundRenderer {
  private width = 1;
  private height = 1;
  private columns = 1;
  private rows = 1;
  private cellWidth = 14;
  private cellHeight = 18;
  private fontSize = 13;
  private preset: AsciiBackgroundPreset = DEFAULT_ASCII_BACKGROUND_PRESET;
  private rainOffsets = new Float32Array();
  private rainSpeeds = new Float32Array();
  private rainGlyphs = new Uint8Array();
  private orbitParticles: OrbitParticle[] = [];
  private starParticles: StarParticle[] = [];

  resize(width: number, height: number, preset: AsciiBackgroundPreset): void {
    this.width = Math.max(1, Math.round(width));
    this.height = Math.max(1, Math.round(height));
    this.preset = preset;

    const baseColumns = Math.ceil(this.width / 14);
    const baseRows = Math.ceil(this.height / 18);
    const cellScale = Math.sqrt(Math.max(1, (baseColumns * baseRows) / MAX_GRID_CELLS));
    this.cellWidth = 14 * cellScale;
    this.cellHeight = 18 * cellScale;
    this.columns = Math.max(1, Math.ceil(this.width / this.cellWidth));
    this.rows = Math.max(1, Math.ceil(this.height / this.cellHeight));
    this.fontSize = clamp(this.cellHeight * 0.72, 11, 18);

    if (preset === "rain") {
      const random = createRandom(0x0a51c9);
      const span = this.rows + Math.max(8, Math.round(this.rows * 0.22));
      this.rainOffsets = new Float32Array(this.columns);
      this.rainSpeeds = new Float32Array(this.columns);
      this.rainGlyphs = new Uint8Array(this.columns);
      for (let column = 0; column < this.columns; column += 1) {
        this.rainOffsets[column] = random() * span;
        this.rainSpeeds[column] = 0.006 + random() * 0.01;
        this.rainGlyphs[column] = Math.floor(random() * RAIN_GLYPHS.length);
      }
    } else if (preset === "orbit") {
      const random = createRandom(0x0b17b1);
      const count = Math.round(clamp((this.columns * this.rows) / 55, 36, 120));
      this.orbitParticles = Array.from({ length: count }, (_, index) => ({
        centerColumn: (0.18 + (index % 3) * 0.32 + (random() - 0.5) * 0.04) * this.columns,
        centerRow: (0.2 + random() * 0.6) * this.rows,
        radiusColumns: 2 + random() * Math.min(18, this.columns * 0.14),
        radiusRows: 1.5 + random() * Math.min(10, this.rows * 0.16),
        angle: random() * TAU,
        speed: (0.00012 + random() * 0.00025) * (random() > 0.5 ? 1 : -1),
        glyph: Math.floor(random() * ORBIT_HEAD_GLYPHS.length),
      }));
    } else if (preset === "starfield") {
      const random = createRandom(0x0c73a2);
      const count = Math.round(clamp((this.columns * this.rows) / 24, 56, 180));
      this.starParticles = Array.from({ length: count }, () => ({
        angle: random() * TAU,
        depth: random(),
        speed: 0.000018 + random() * 0.000032,
        glyph: Math.floor(random() * RAIN_GLYPHS.length),
      }));
    }
  }

  draw(
    context: CanvasRenderingContext2D,
    time: number,
    accent: AsciiRgb,
    options: AsciiBackgroundDrawOptions = {},
  ): void {
    context.clearRect(0, 0, this.width, this.height);
    context.font = `500 ${this.fontSize}px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`;
    context.textBaseline = "top";
    context.globalAlpha = 1;
    const syncBlend = clamp(options.syncBlend ?? 0, 0, 1);
    if (syncBlend <= 0.001) {
      this.drawPreset(context, time, accent);
      return;
    }
    const eased = syncBlend * syncBlend * (3 - 2 * syncBlend);
    if (eased < 0.995) {
      context.save();
      context.globalAlpha = 1 - eased;
      this.drawPreset(context, time, accent);
      context.restore();
    }
    context.save();
    this.drawSyncTransfer(
      context,
      time,
      options.syncColor ?? accent,
      eased,
      options.syncResult,
    );
    context.restore();
  }

  private drawPreset(
    context: CanvasRenderingContext2D,
    time: number,
    accent: AsciiRgb,
  ): void {
    if (this.preset === "rain") this.drawRain(context, time, accent);
    else if (this.preset === "wave") this.drawWave(context, time, accent);
    else if (this.preset === "orbit") this.drawOrbit(context, time, accent);
    else if (this.preset === "terrain") this.drawTerrain(context, time, accent);
    else if (this.preset === "aurora") this.drawAurora(context, time, accent);
    else if (this.preset === "vortex") this.drawVortex(context, time, accent);
    else if (this.preset === "pulse") this.drawPulse(context, time, accent);
    else this.drawStarfield(context, time, accent);
  }

  private drawSyncTransfer(
    context: CanvasRenderingContext2D,
    time: number,
    accent: AsciiRgb,
    progress: number,
    result?: AsciiSyncResult,
  ): void {
    const rowSpan = Math.max(1, this.rows - 1);
    const columnSpan = Math.max(1, this.columns - 1);
    const period = this.columns + 24;
    const tick = Math.floor(time / 48) + Math.floor(time / 180);
    const scanColumn = mod(time * 0.026, this.columns + 10) - 5;

    for (let row = 0; row < this.rows; row += 1) {
      const direction = row % 3 === 0 ? -1 : 1;
      const baseSpeed = 0.018 + ((row * 13) % 7) * 0.0038;
      for (let stream = 0; stream < 2; stream += 1) {
        const offset = stream * period * 0.52 + row * 11;
        const travel = mod(
          time * baseSpeed * (stream === 0 ? 1 : 0.82) + offset,
          period,
        );
        const head = travel - 8;
        const streamLength = clamp(
          Math.round(this.columns * 0.07) + 4 + ((row + stream * 3) % 5) * 2,
          5,
          20,
        );
        for (let trail = streamLength - 1; trail >= 0; trail -= 1) {
          const column = direction > 0
            ? Math.floor(head - trail)
            : Math.floor(this.columns - 1 - (head - trail));
          if (column < 0 || column >= this.columns) continue;
          if ((column + row + stream * 5 + tick) % 7 === 0) continue;
          const order = clamp(
            (row / rowSpan) * 0.66 + (column / columnSpan) * 0.34,
            0,
            1,
          );
          const reveal = clamp((progress * 1.6 - order) / 0.6, 0, 1);
          if (reveal <= 0.01) continue;
          const intensity = 1 - trail / (streamLength + 1);
          const glyphIndex = mod(
            column * 11 + row * 7 + trail * 3 + stream * 13 + tick,
            SYNC_TRANSFER_GLYPHS.length,
          );
          context.fillStyle = rgba(
            accent,
            reveal * (trail === 0 ? 0.78 : 0.08 + intensity * 0.46),
          );
          context.fillText(
            SYNC_TRANSFER_GLYPHS[glyphIndex],
            column * this.cellWidth,
            row * this.cellHeight,
          );
        }
      }

      const guideStart = mod(
        Math.floor(time * (0.006 + (row % 4) * 0.0015) * direction) + row * 5,
        9,
      );
      for (let column = guideStart; column < this.columns; column += 9) {
        const order = clamp(
          (row / rowSpan) * 0.66 + (column / columnSpan) * 0.34,
          0,
          1,
        );
        const reveal = clamp((progress * 1.6 - order) / 0.6, 0, 1);
        if (reveal <= 0.01) continue;
        context.fillStyle = rgba(accent, reveal * 0.13);
        context.fillText(
          SYNC_LANE_GLYPHS[mod(column + row + tick, SYNC_LANE_GLYPHS.length)],
          column * this.cellWidth,
          row * this.cellHeight,
        );
      }

      const scan = Math.round(scanColumn);
      if (scan >= 0 && scan < this.columns) {
        const order = clamp(
          (row / rowSpan) * 0.66 + (scan / columnSpan) * 0.34,
          0,
          1,
        );
        const reveal = clamp((progress * 1.6 - order) / 0.6, 0, 1);
        if (reveal > 0.01) {
          context.fillStyle = rgba(accent, reveal * 0.4);
          context.fillText("|", scan * this.cellWidth, row * this.cellHeight);
        }
      }
    }

    if (!result) return;
    const pulse = (time % 760) / 760;
    const centerColumn = (this.columns - 1) / 2;
    const centerRow = (this.rows - 1) / 2;
    const radiusColumns = clamp(this.columns * 0.2, 9, 28);
    const radiusRows = clamp(this.rows * 0.19, 5, 13);
    const ringScale = 0.34 + pulse * 0.92;
    for (let index = 0; index < 48; index += 1) {
      const angle = (index / 48) * TAU;
      const column = Math.round(centerColumn + Math.cos(angle) * radiusColumns * ringScale);
      const row = Math.round(centerRow + Math.sin(angle) * radiusRows * ringScale);
      if (column < 0 || column >= this.columns || row < 0 || row >= this.rows) continue;
      context.fillStyle = rgba(accent, (1 - pulse) * progress * 0.52);
      context.fillText(
        index % 4 === 0 ? "+" : index % 2 === 0 ? "-" : ".",
        column * this.cellWidth,
        row * this.cellHeight,
      );
    }
    context.save();
    context.font = `700 ${Math.max(22, this.fontSize * 2.3)}px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`;
    context.textAlign = "center";
    context.textBaseline = "middle";
    context.fillStyle = rgba(accent, progress * 0.82);
    context.fillText(
      result === "success" ? "[ OK ]" : "[ ERR ]",
      this.width / 2,
      this.height / 2,
    );
    context.restore();
  }

  private drawRain(
    context: CanvasRenderingContext2D,
    time: number,
    accent: AsciiRgb,
  ): void {
    const trail = clamp(Math.round(this.rows * 0.22), 7, 14);
    const span = this.rows + trail;
    for (let depth = trail - 1; depth >= 0; depth -= 1) {
      const intensity = 1 - depth / trail;
      context.fillStyle = rgba(accent, depth === 0 ? 0.68 : 0.06 + intensity * 0.4);
      for (let column = 0; column < this.columns; column += 1) {
        const position =
          (time * this.rainSpeeds[column] + this.rainOffsets[column]) % span;
        const row = Math.floor(position) - depth;
        if (row < 0 || row >= this.rows) continue;
        const glyphIndex =
          (this.rainGlyphs[column] + row * 3 + Math.floor(time * 0.002)) %
          RAIN_GLYPHS.length;
        context.fillText(
          RAIN_GLYPHS[glyphIndex],
          column * this.cellWidth,
          row * this.cellHeight,
        );
      }
    }
  }

  private drawWave(
    context: CanvasRenderingContext2D,
    time: number,
    accent: AsciiRgb,
  ): void {
    const phase = time * 0.00025;
    context.fillStyle = rgba(accent, 0.46);
    for (let row = 0; row < this.rows; row += 1) {
      const y = row * 0.36;
      for (let column = 0; column < this.columns; column += 1) {
        const x = column * 0.25;
        const value =
          Math.sin(x + phase * 1.6 + y * 0.18) * 0.5 +
          Math.cos(y * 0.72 - phase * 0.8 + x * 0.14) * 0.32 +
          Math.sin((x - y) * 0.38 + phase) * 0.18;
        const glyphIndex = Math.floor(clamp((value + 1) / 2, 0, 0.999) * ASCII_RAMP.length);
        if (glyphIndex === 0) continue;
        context.fillText(
          ASCII_RAMP[glyphIndex],
          column * this.cellWidth,
          row * this.cellHeight,
        );
      }
    }
  }

  private drawOrbit(
    context: CanvasRenderingContext2D,
    time: number,
    accent: AsciiRgb,
  ): void {
    const drift = Math.floor(time * 0.00035);
    context.fillStyle = rgba(accent, 0.14);
    for (let row = 0; row < this.rows; row += 1) {
      for (let column = 0; column < this.columns; column += 1) {
        if ((column * 7 + row * 13 + drift) % 43 !== 0) continue;
        context.fillText(".", column * this.cellWidth, row * this.cellHeight);
      }
    }

    const trail = 6;
    for (let depth = trail - 1; depth >= 0; depth -= 1) {
      const intensity = 1 - depth / trail;
      context.fillStyle = rgba(accent, depth === 0 ? 0.66 : 0.08 + intensity * 0.34);
      for (const particle of this.orbitParticles) {
        const angle = particle.angle + time * particle.speed - depth * 0.065;
        const wobble = Math.sin(angle * 0.7 + particle.glyph) * 1.15;
        const column = Math.round(
          particle.centerColumn +
            Math.cos(angle) * particle.radiusColumns +
            wobble,
        );
        const row = Math.round(
          particle.centerRow +
            Math.sin(angle) * particle.radiusRows +
            Math.cos(angle * 0.5) * 0.8,
        );
        if (column < 0 || column >= this.columns || row < 0 || row >= this.rows) continue;
        const glyph =
          depth === 0
            ? ORBIT_HEAD_GLYPHS[(particle.glyph + column) % ORBIT_HEAD_GLYPHS.length]
            : ORBIT_TRAIL_GLYPHS[(particle.glyph + depth + row) % ORBIT_TRAIL_GLYPHS.length];
        context.fillText(glyph, column * this.cellWidth, row * this.cellHeight);
      }
    }
  }

  private drawTerrain(
    context: CanvasRenderingContext2D,
    time: number,
    accent: AsciiRgb,
  ): void {
    const phase = time * 0.00022;
    context.fillStyle = rgba(accent, 0.42);
    for (let row = 0; row < this.rows; row += 1) {
      const y = row * 0.34;
      for (let column = 0; column < this.columns; column += 1) {
        const x = column * 0.28;
        const warp = Math.sin(y * 0.2 + phase * 0.8) * 1.4;
        const value =
          Math.sin(x * 0.22 + warp + phase) * 0.56 +
          Math.cos(y * 0.19 - phase * 0.6) * 0.28 +
          Math.sin((x + y) * 0.12 + phase * 0.45) * 0.16;
        const glyphIndex = Math.floor(clamp((value + 1) / 2, 0, 0.999) * ASCII_RAMP.length);
        if (glyphIndex === 0) continue;
        context.fillText(
          ASCII_RAMP[glyphIndex],
          column * this.cellWidth,
          row * this.cellHeight,
        );
      }
    }
  }

  private drawAurora(
    context: CanvasRenderingContext2D,
    time: number,
    accent: AsciiRgb,
  ): void {
    const phase = time * 0.00016;
    context.fillStyle = rgba(accent, 0.44);
    for (let row = 0; row < this.rows; row += 1) {
      const vertical = row * 0.21;
      const curtain = Math.sin(vertical + phase * 0.45) * 1.5;
      for (let column = 0; column < this.columns; column += 1) {
        const horizontal = column * 0.115;
        const firstRibbon = Math.sin(horizontal + curtain + phase);
        const secondRibbon = Math.sin(
          horizontal * 0.42 - vertical * 0.68 - phase * 0.72 + curtain * 0.3,
        );
        const fineRipple = Math.sin(horizontal * 1.55 + vertical * 0.24 + phase * 1.8);
        const value = firstRibbon * 0.48 + secondRibbon * 0.36 + fineRipple * 0.16;
        if (value < 0.04) continue;
        const glyphIndex = Math.floor(
          clamp((value + 0.18) / 1.18, 0, 0.999) * ASCII_RAMP.length,
        );
        context.fillText(
          ASCII_RAMP[glyphIndex],
          column * this.cellWidth,
          row * this.cellHeight,
        );
      }
    }
  }

  private drawVortex(
    context: CanvasRenderingContext2D,
    time: number,
    accent: AsciiRgb,
  ): void {
    const phase = time * 0.00024;
    const centerColumn = (this.columns - 1) * 0.5;
    const centerRow = (this.rows - 1) * 0.5;
    const rowScale = this.cellHeight / this.cellWidth;
    context.fillStyle = rgba(accent, 0.42);
    for (let row = 0; row < this.rows; row += 1) {
      const dy = (row - centerRow) * rowScale;
      for (let column = 0; column < this.columns; column += 1) {
        const dx = column - centerColumn;
        const radius = Math.hypot(dx, dy);
        const angle = Math.atan2(dy, dx);
        const spiral = Math.sin(angle * 3 + radius * 0.42 - phase * 2.1);
        const fold = Math.cos(angle * 2 - radius * 0.23 + phase);
        const value = spiral * 0.68 + fold * 0.32;
        if (value < 0.02) continue;
        const glyphIndex = Math.floor(
          clamp((value + 0.08) / 1.08, 0, 0.999) * ASCII_RAMP.length,
        );
        context.fillText(
          ASCII_RAMP[glyphIndex],
          column * this.cellWidth,
          row * this.cellHeight,
        );
      }
    }
  }

  private drawPulse(
    context: CanvasRenderingContext2D,
    time: number,
    accent: AsciiRgb,
  ): void {
    const phase = time * 0.00155;
    const centerColumn = (this.columns - 1) * 0.5;
    const centerRow = (this.rows - 1) * 0.5;
    const rowScale = this.cellHeight / this.cellWidth;
    const maximumRadius = Math.hypot(centerColumn, centerRow * rowScale);
    context.fillStyle = rgba(accent, 0.46);
    for (let row = 0; row < this.rows; row += 1) {
      const dy = (row - centerRow) * rowScale;
      for (let column = 0; column < this.columns; column += 1) {
        const dx = column - centerColumn;
        const radius = Math.hypot(dx, dy);
        const normalizedRadius = radius / Math.max(1, maximumRadius);
        const angle = Math.atan2(dy, dx);
        const wave = Math.sin(
          radius * 0.48 - phase * 2.3 + Math.sin(angle * 3 + phase) * 0.32,
        );
        const value = (wave * 0.5 + 0.5) * (1 - normalizedRadius * 0.52);
        if (value < 0.2) continue;
        const glyphIndex = Math.floor(clamp(value, 0, 0.999) * ASCII_RAMP.length);
        context.fillText(
          ASCII_RAMP[glyphIndex],
          column * this.cellWidth,
          row * this.cellHeight,
        );
      }
    }
  }

  private drawStarfield(
    context: CanvasRenderingContext2D,
    time: number,
    accent: AsciiRgb,
  ): void {
    const centerColumn = (this.columns - 1) * 0.5;
    const centerRow = (this.rows - 1) * 0.5;
    const columnRadius = Math.max(1, this.columns * 0.62);
    const rowRadius = Math.max(1, this.rows * 0.62);
    for (const star of this.starParticles) {
      const progress = (star.depth + time * star.speed) % 1;
      const perspective = progress * progress;
      const trailProgress = Math.max(0, progress - 0.028);
      const trailPerspective = trailProgress * trailProgress;
      const cosine = Math.cos(star.angle);
      const sine = Math.sin(star.angle);
      const column = centerColumn + cosine * columnRadius * perspective;
      const row = centerRow + sine * rowRadius * perspective;
      if (column < 0 || column >= this.columns || row < 0 || row >= this.rows) continue;
      const glyph =
        RAIN_GLYPHS[(star.glyph + Math.floor(progress * 5)) % RAIN_GLYPHS.length];
      context.fillStyle = rgba(accent, 0.12 + perspective * 0.58);
      context.fillText(glyph, Math.round(column) * this.cellWidth, Math.round(row) * this.cellHeight);

      const trailColumn = centerColumn + cosine * columnRadius * trailPerspective;
      const trailRow = centerRow + sine * rowRadius * trailPerspective;
      if (
        trailProgress > 0 &&
        trailColumn >= 0 &&
        trailColumn < this.columns &&
        trailRow >= 0 &&
        trailRow < this.rows
      ) {
        context.fillStyle = rgba(accent, 0.05 + perspective * 0.2);
        context.fillText(
          ".",
          Math.round(trailColumn) * this.cellWidth,
          Math.round(trailRow) * this.cellHeight,
        );
      }
    }
  }
}
