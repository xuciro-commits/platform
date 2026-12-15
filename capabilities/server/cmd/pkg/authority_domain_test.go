package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestPkgCheckEnforcesAuthorityDomainAndRoundTripsSplit(t *testing.T) {
	root := t.TempDir()
	writePkgFile := func(pkg, rel, content string) {
		t.Helper()
		if err := writeFile(filepath.Join(root, pkg, rel), content); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Master-data package "partner" with explicit authorityDomain: partner
	writePkgFile("partner", "package.yaml", `id: partner
version: 0.1.0
namespace: partner
authorityDomain: partner
title: Partner Master
description: Partner authority domain
roots:
  - app: build
    kind: object
    name: partner.account
`)
	writePkgFile("partner", "objects/account/object.yaml", `name: account
namespace: partner
authorityDomain: partner
title: Account
plural: Accounts
export: true
display: title
fields:
  - name: title
    title: Title
    type: text
    required: true
    sourceType: user-input
  - name: tier
    title: Tier
    type: text
    sourceType: user-input
`)
	writePkgFile("partner", "locales/zh-CN.yaml", `Partner Master: 往来主数据
Partner authority domain: 往来权威域
Account: 账户
Accounts: 账户
Title: 名称
Tier: 等级
`)

	// 2. Capability contract package "reserve-contract"
	writePkgFile("reserve-contract", "package.yaml", `id: reserve-contract
version: 0.1.0
namespace: reservecontract
authorityDomain: reservecontract
title: Reserve Contract
description: Reservation capability contract
contracts: {}
roots:
  - app: build
    kind: contract
    name: stock.hold
`)
	writePkgFile("reserve-contract", "contracts/stock.hold.yaml", `name: stock.hold
major: 1
title: Stock Hold
description: Request stock hold asynchronously
actions:
  - name: hold
    title: Hold stock
    payload:
      - name: ordercode
        label: Order code
        type: text
tests:
  - name: holds
    title: Hold stock
    action: hold
    payload: {ordercode: SO-1}
`)
	writePkgFile("reserve-contract", "locales/zh-CN.yaml", `Reserve Contract: 预留契约
Reservation capability contract: 库存预留能力契约
Stock Hold: 库存预留
Request stock hold asynchronously: 异步请求库存预留
Hold stock: 预留库存
Order code: 订单编码
`)

	// 3. Application package "orderdesk" reading partner.account via live derivation
	// and collaborating across authority domains exclusively via deferred capability request!
	writePkgFile("orderdesk", "package.yaml", `id: orderdesk
version: 0.1.0
namespace: orderdesk
authorityDomain: orderdesk
title: Order Desk
description: Order desk authority domain
requires:
  - partner@^0.1.0
  - reserve-contract@^0.1.0
contracts:
  optional:
    - stock.hold/1
roots:
  - app: build
    kind: app
    name: orderapp
`)
	validOrderAction := `title: Confirm
roles: [clerk]
from: [draft]
uses: [stock.hold/1#hold]
transaction:
  steps:
    - target: $subject
      set:
        state: "'confirmed'"
    - name: askhold
      request: stock.hold/1#hold
      deferred: true
      optional: true
      key: concat('HOLD-', code)
      with:
        ordercode: code
`
	writePkgFile("orderdesk", "objects/salesorder/object.yaml", `name: salesorder
namespace: orderdesk
authorityDomain: orderdesk
title: Sales order
plural: Sales orders
display: code
access:
  - role: clerk
    read: all
    create: true
    edit: true
fields:
  - name: code
    title: Code
    type: text
    required: true
    sourceType: user-input
  - name: customer
    title: Customer
    type: reference
    ref: partner.account
  - name: customertier
    title: Customer tier
    type: text
    readOnly: true
    live: customer.tier
states:
  - name: draft
    title: Draft
  - name: confirmed
    title: Confirmed
actions:
  - confirm
`)
	writePkgFile("orderdesk", "objects/salesorder/actions/confirm.yaml", validOrderAction)
	writePkgFile("orderdesk", "applications/orderapp.yaml", `name: orderapp
title: Order App
icon: shopping-bag
pages:
  - orderdesk.salesorder
resources:
  - app: build
    kind: object
    name: orderdesk.salesorder
`)
	writePkgFile("orderdesk", "locales/zh-CN.yaml", `Order Desk: 订单台
Order desk authority domain: 订单权威域
Order App: 订单应用
Sales order: 销售订单
Sales orders: 销售订单
clerk: 业务员
Code: 订单编码
Customer: 客户
Customer tier: 客户等级
Draft: 草稿
Confirmed: 已确认
Confirm: 确认
`)

	for _, pkg := range []string{"partner", "reserve-contract", "orderdesk"} {
		if _, err := lockPackage(filepath.Join(root, pkg)); err != nil {
			t.Fatalf("lockPackage %s failed: %v", pkg, err)
		}
	}
	var out bytes.Buffer
	if err := run([]string{"check", "-packages", root}, &out); err != nil {
		t.Fatalf("expected valid multi-authority package set to pass pkg check, got: %v\n%s", err, out.String())
	}

	// 4. Verify pkg split round-trip preserves explicit authorityDomain cleanly!
	orderBuilt, err := check(filepath.Join(root, "orderdesk"))
	if err != nil {
		t.Fatalf("check orderdesk: %v", err)
	}
	if orderBuilt.descriptor.AuthorityDomain != "orderdesk" {
		t.Fatalf("expected descriptor.AuthorityDomain == orderdesk, got %q", orderBuilt.descriptor.AuthorityDomain)
	}
	artifactPath := filepath.Join(root, "orderdesk-0.1.0.json")
	if err := writeFile(artifactPath, orderBuilt.artifact); err != nil {
		t.Fatal(err)
	}
	splitParent := t.TempDir()
	// Copy sibling dependencies so requiredTypes resolves during split/lock/check
	for _, dep := range []string{"partner", "reserve-contract"} {
		depBuilt, err := build(filepath.Join(root, dep), nil)
		if err != nil {
			t.Fatal(err)
		}
		depArt := filepath.Join(splitParent, dep+"-0.1.0.json")
		if err := writeFile(depArt, depBuilt.artifact); err != nil {
			t.Fatal(err)
		}
		if err := split(depArt, filepath.Join(splitParent, dep)); err != nil {
			t.Fatalf("split %s: %v", dep, err)
		}
	}
	splitOrderDir := filepath.Join(splitParent, "orderdesk")
	if err := split(artifactPath, splitOrderDir); err != nil {
		t.Fatalf("split orderdesk failed: %v", err)
	}
	rebuilt, err := check(splitOrderDir)
	if err != nil {
		t.Fatalf("check split orderdesk failed: %v", err)
	}
	if err := equivalent([]byte(orderBuilt.artifact), []byte(rebuilt.artifact)); err != nil {
		t.Fatalf("split round-trip differed: %v", err)
	}

	// 5. Mutating a foreign authority record synchronously ($subject.customer) MUST fail pkg check statically (-install=false)!
	writePkgFile("orderdesk", "objects/salesorder/actions/confirm.yaml", `title: Confirm
roles: [clerk]
from: [draft]
transaction:
  steps:
    - name: illegalwrite
      target: $subject.customer
      set:
        tier: "'VIP'"
`)
	if _, err := lockPackage(filepath.Join(root, "orderdesk")); err == nil || !strings.Contains(err.Error(), "cannot synchronously update partner.account in authority domain") {
		t.Fatalf("expected static cross-authority synchronous write rejection during pkg lock/build, got: %v", err)
	}

	// 6. Spoofing authorityDomain in package.yaml MUST fail pkg build/check!
	writePkgFile("orderdesk", "objects/salesorder/actions/confirm.yaml", validOrderAction)
	writePkgFile("orderdesk", "package.yaml", `id: orderdesk
version: 0.1.0
namespace: orderdesk
authorityDomain: partner
title: Order Desk
description: Order desk authority domain
requires:
  - partner@^0.1.0
  - reserve-contract@^0.1.0
contracts:
  optional:
    - stock.hold/1
roots:
  - app: build
    kind: app
    name: orderapp
`)
	if _, err := lockPackage(filepath.Join(root, "orderdesk")); err == nil || !strings.Contains(err.Error(), "cannot spoof foreign authority") {
		t.Fatalf("expected authorityDomain spoofing rejection, got: %v", err)
	}
}
