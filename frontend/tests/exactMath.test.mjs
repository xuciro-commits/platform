import { deepStrictEqual as same, equal } from "node:assert/strict";
import { test } from "node:test";
import { detectConservation, exactRatio, formatScaled, parseScaled, rollupRows } from "../src/pages/expression/exactMath.ts";

test("BigInt fixed-point scaling sums decimal strings and K87 integer minor-unit money without float drift", () => {
  const a = parseScaled("0.1");
  const b = parseScaled("0.2");
  equal(formatScaled(a + b, 4), "0.3");

  const moneyField = { name: "amount", title: "Amount", type: "money" };
  const rows = [
    { amount: { amount: "24500010", currency: "CNY" } },
    { amount: { amount: "83000020", currency: "CNY" } },
    { amount: { amount: "5", currency: "CNY" } },
  ];
  const rolled = rollupRows(rows, moneyField);
  equal(rolled.kind, "money");
  same(rolled.formatted, { amount: "107500035", currency: "CNY" });
});

test("mixed currencies and incompatible quantity units never fabricate a combined sum", () => {
  const moneyField = { name: "amount", title: "Amount", type: "money" };
  const rolled = rollupRows(
    [
      { amount: { amount: "10000", currency: "CNY" } },
      { amount: { amount: "5000", currency: "USD" } },
    ],
    moneyField,
  );
  equal(rolled.kind, "mixed");
  same(rolled.currencies, ["CNY", "USD"]);

  const qtyField = { name: "qty", title: "Qty", type: "quantity" };
  const mismatchedQty = rollupRows(
    [
      { qty: { amount: "3", unit: "kg" } },
      { qty: { amount: "5", unit: "pcs" } },
    ],
    qtyField,
  );
  equal(mismatchedQty, undefined);

  const normalizedQty = rollupRows(
    [
      { qty: { amount: "1", unit: "kg", baseAmount: "1000", baseUnit: "g" } },
      { qty: { amount: "500", unit: "g", baseAmount: "500", baseUnit: "g" } },
    ],
    qtyField,
  );
  equal(normalizedQty.text, "1500");
  equal(normalizedQty.unit, "g");
});

test("dual-entry conservation detects balanced and imbalanced debit/credit pairs", () => {
  const fields = [
    { name: "debit", title: "Debit", type: "money" },
    { name: "credit", title: "Credit", type: "money" },
  ];
  const balanced = detectConservation(
    [
      { debit: { amount: "120050", currency: "CNY" }, credit: { amount: "0", currency: "CNY" } },
      { debit: { amount: "0", currency: "CNY" }, credit: { amount: "120050", currency: "CNY" } },
    ],
    fields,
  );
  equal(balanced.balanced, true);
  equal(balanced.deltaText, undefined);

  const imbalanced = detectConservation(
    [{ debit: { amount: "120050", currency: "CNY" }, credit: { amount: "100000", currency: "CNY" } }],
    fields,
  );
  equal(imbalanced.balanced, false);
  equal(imbalanced.deltaText, "200.50");
  equal(exactRatio(parseScaled("250"), parseScaled("1000")), 0.25);
});
