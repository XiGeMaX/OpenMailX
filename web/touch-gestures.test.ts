import assert from "node:assert/strict";
import test from "node:test";
import {
  activateSwipeReveal,
  closeActiveSwipeReveal,
  deactivateSwipeReveal,
  pullRefreshDistance,
  resolveTouchGestureAxis,
} from "./src/touchGestures.ts";

test("小范围抖动不会激活上下拉或横向滑动", () => {
  assert.equal(resolveTouchGestureAxis(5, 7), null);
});

test("手势按主轴锁定，横向与纵向不会同时生效", () => {
  assert.equal(resolveTouchGestureAxis(24, 10), "horizontal");
  assert.equal(resolveTouchGestureAxis(12, 26), "vertical");
  assert.equal(resolveTouchGestureAxis(-28, 18), "horizontal");
});

test("下拉同步距离带阻尼和上限，上滑返回零", () => {
  assert.equal(pullRefreshDistance(-30), 0);
  assert.equal(pullRefreshDistance(100, 104, 0.52), 52);
  assert.equal(pullRefreshDistance(1000, 104, 0.52), 104);
});

test("同一时间只保留一个已展开的滑动操作", () => {
  const closed: string[] = [];
  const closeFirst = () => closed.push("first");
  const closeSecond = () => closed.push("second");
  activateSwipeReveal(closeFirst);
  activateSwipeReveal(closeSecond);
  assert.deepEqual(closed, ["first"]);
  deactivateSwipeReveal(closeFirst);
  closeActiveSwipeReveal();
  assert.deepEqual(closed, ["first", "second"]);
});
