export interface MotionPoint {
  x: number;
  y: number;
}

export function normalizeMotionPoint(point: MotionPoint, scale: number): MotionPoint {
  if (scale === 1) return point;
  return {
    x: point.x / scale,
    y: point.y / scale,
  };
}
