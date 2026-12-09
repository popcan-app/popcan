package scripthost

const preludeJS = `(function () {
  "use strict";
  var tests = [];
  function fn(spec, impl) {
    if (typeof spec === "function") { impl = spec; spec = {}; }
    if (typeof impl !== "function") throw new TypeError("fn needs an implementation");
    var f = function (params) { return impl(params === undefined ? {} : params); };
    Object.defineProperty(f, "__popcanFn", { value: spec || {} });
    return f;
  }
  function ext(base, o) { return Object.assign(base, o || {}); }
  var s = {
    string: function (o) { return ext({ type: "string" }, o); },
    number: function (o) { return ext({ type: "number" }, o); },
    integer: function (o) { return ext({ type: "integer" }, o); },
    boolean: function (o) { return ext({ type: "boolean" }, o); },
    any: function (o) { return ext({}, o); },
    array: function (items, o) { return ext({ type: "array", items: items }, o); },
    object: function (props, o) {
      var p = {}, req = [];
      Object.keys(props || {}).sort().forEach(function (k) {
        var v = props[k];
        if (v && v.__optional) { var c = Object.assign({}, v); delete c.__optional; p[k] = c; }
        else { p[k] = v; req.push(k); }
      });
      return ext({ type: "object", properties: p, required: req, additionalProperties: false }, o);
    },
    record: function (values, o) { return ext({ type: "object", additionalProperties: values }, o); },
    optional: function (x) { return Object.assign({}, x, { __optional: true }); },
    nullable: function (x) { return { anyOf: [x, { type: "null" }] }; },
    enum: function (vals) { return { enum: vals.slice() }; },
    literal: function (v) { return { const: v }; },
  };
  function strs(a) { return Array.isArray(a) ? a.map(String) : []; }
  function describe(exp) {
    var fns = [];
    Object.keys(exp).sort().forEach(function (name) {
      var v = exp[name];
      if (typeof v !== "function" || !v.__popcanFn) return;
      var sp = v.__popcanFn;
      fns.push({
        name: name, why: String(sp.why || ""), params: sp.params, returns: sp.returns,
        needs: strs(sp.needs), mutates: !!sp.mutates, risk: strs(sp.risk), timeoutMs: Number(sp.timeoutMs || 0),
      });
    });
    return { meta: exp.meta || {}, functions: fns };
  }
  function invoke(exp, name, params) {
    var f = Object.prototype.hasOwnProperty.call(exp, name) ? exp[name] : undefined;
    if (typeof f !== "function" || !f.__popcanFn) {
      var e = new Error("no such function");
      e.__popcanNotFound = true;
      throw e;
    }
    return f(JSON.parse(params));
  }
  function test(name, f) { tests.push({ name: String(name), f: f }); }
  function testNames() { return tests.map(function (t) { return t.name; }); }
  function runTest(i) { return tests[i].f({}); }
  function show(v) { try { return JSON.stringify(v); } catch (e) { return String(v); } }
  function canon(v) {
    if (Array.isArray(v)) return v.map(canon);
    if (v && typeof v === "object") {
      var o = {};
      Object.keys(v).sort().forEach(function (k) { o[k] = canon(v[k]); });
      return o;
    }
    return v;
  }
  function fail(msg) { throw new Error(msg); }
  function expect(actual) {
    return {
      toBe: function (x) { if (actual !== x) fail("expected " + show(actual) + " to be " + show(x)); },
      toEqual: function (x) { if (show(canon(actual)) !== show(canon(x))) fail("expected " + show(actual) + " to equal " + show(x)); },
      toBeTruthy: function () { if (!actual) fail("expected " + show(actual) + " to be truthy"); },
      toBeFalsy: function () { if (actual) fail("expected " + show(actual) + " to be falsy"); },
      toContain: function (x) { if (actual == null || actual.indexOf(x) < 0) fail("expected " + show(actual) + " to contain " + show(x)); },
      toHaveLength: function (n) { if (actual == null || actual.length !== n) fail("expected length " + n); },
      toThrow: function () {
        var threw = false;
        try { actual(); } catch (e) { threw = true; }
        if (!threw) fail("expected a throw");
      },
    };
  }
  function makeStep(label, begin, end) {
    var depth = 0;
    return function step(name, f) {
      name = String(name);
      label(name);
      if (typeof f !== "function") return undefined;
      var top = depth === 0;
      if (top) {
        var plan = begin(name);
        if (plan.skip) return plan.result;
      }
      depth++;
      var r;
      try { r = f(); } catch (e) { depth--; if (top) end(name, undefined, true); throw e; }
      if (r && typeof r.then === "function") {
        return r.then(function (v) { depth--; if (top) end(name, v, false); return v; },
          function (e) { depth--; if (top) end(name, undefined, true); throw e; });
      }
      depth--;
      if (top) end(name, r, false);
      return r;
    };
  }
  return { fn: fn, s: s, test: test, expect: expect, describe: describe, invoke: invoke, testNames: testNames, runTest: runTest, makeStep: makeStep };
})()`
