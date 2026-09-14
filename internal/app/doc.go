// Package app 是唯一应用用例层：全部业务用例与 *Request 入参放在这里。
//
//	httpapi/api → app.<usecase>.Service（Bind app.*Request）
//	app         → module 的实体 / Repository 接口 / 领域工具
//	module/*/repo → ent（Cli(ctx)）
//
// module 不再提供 Service。跨域事务由全局 Runtime 编排，事务状态通过 context 传播。
package app
