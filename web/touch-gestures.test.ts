import assert from "node:assert/strict";
import test from "node:test";
import {
  GestureVelocityTracker,
  activateSwipeReveal,
  closeActiveSwipeReveal,
  constrainWithRubberBand,
  deactivateSwipeReveal,
  pullRefreshDistance,
  resolveTouchGestureAxis,
  shouldCommitGesture,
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
  assert.ok(pullRefreshDistance(260, 104, 0.52) < 104);
  assert.ok(pullRefreshDistance(260, 104, 0.52) > pullRefreshDistance(180, 104, 0.52));
});

test("手势速度使用最近一次移动，停顿后释放不会误判为甩动", () => {
  const tracker = new GestureVelocityTracker();
  tracker.reset(0, 100);
  tracker.sample(48, 124);
  assert.ok(tracker.velocityAt(136) > 1000);
  tracker.sample(30, 148);
  assert.ok(tracker.velocityAt(156) < 0);
  assert.equal(tracker.velocityAt(200), 0);
});

test("距离或同向快扫都能提交，反向快扫始终优先取消", () => {
  assert.equal(
    shouldCommitGesture({
      offset: 48,
      velocity: 0,
      distanceThreshold: 44,
      velocityThreshold: 620,
    }),
    true,
  );
  assert.equal(
    shouldCommitGesture({
      offset: 16,
      velocity: 800,
      distanceThreshold: 44,
      velocityThreshold: 620,
    }),
    true,
  );
  assert.equal(
    shouldCommitGesture({
      offset: 70,
      velocity: -260,
      distanceThreshold: 44,
      velocityThreshold: 620,
    }),
    false,
  );
  assert.equal(
    shouldCommitGesture({
      offset: 0,
      velocity: -800,
      distanceThreshold: 44,
      velocityThreshold: 620,
    }),
    false,
  );
});

test("边界内保持一比一跟手，越界后按弹性递减而不是硬停", () => {
  assert.equal(constrainWithRubberBand(72, 0, 96), 72);
  assert.ok(constrainWithRubberBand(140, 0, 96) > 96);
  assert.ok(constrainWithRubberBand(140, 0, 96) < 140);
  assert.ok(
    constrainWithRubberBand(340, 0, 96) - constrainWithRubberBand(240, 0, 96) <
      constrainWithRubberBand(240, 0, 96) - constrainWithRubberBand(140, 0, 96),
  );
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
