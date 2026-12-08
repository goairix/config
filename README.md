# goairix/config

核心模块 `github.com/goairix/config` 提供本地 YAML 加载、合并和热更新。只用本地文件的服务直接导入核心模块即可。

使用 etcd 的服务还需要添加独立子模块：

```sh
go get github.com/goairix/config/source/etcd
```

```go
import (
	"github.com/goairix/config"
	_ "github.com/goairix/config/source/etcd"
)
```

导入时注册名为 `etcd` 的配置源，`config_center.type` 选择后端。每个服务配置自己的 etcd key 和业务字段。

```yaml
config_center:
  type: etcd
  etcd:
    endpoints: ["127.0.0.1:2379"]
    key: /order-service/config
    timeout: 5s
port: 8080
```

使用账号认证时，`username` 和 `password` 必须成对提供，所有 etcd 地址都必须使用 `https://`，服务运行环境需要信任服务端证书。凭据只能通过独立字段或对应环境变量传入。仅在允许明文传输凭据的开发环境中，可显式设置 `config_center.etcd.allow_insecure_auth: true` 或 `CONFIG_CENTER_ETCD_ALLOW_INSECURE_AUTH=true`。

```go
type Settings struct {
	Port int `mapstructure:"port"`
}

func decode(v *viper.Viper) (*Settings, error) {
	v.AllowEmptyEnv(true)
	if err := v.BindEnv("port", "ORDER_PORT"); err != nil {
		return nil, err
	}
	var settings Settings
	err := v.Unmarshal(&settings)
	return &settings, err
}
```

服务在启动时加载配置，将快照保存到自己的状态中。以下示例中的 ctx 是服务生命周期的 context。

```go
result, err := config.Load("config.yaml", decode)
if err != nil {
	return err
}
defer result.Close()

var current atomic.Pointer[Settings]
current.Store(result.Config)
if err := result.Watch(ctx, current.Store); err != nil {
	return err
}
// 在服务运行期间通过 current.Load() 读取最近一次发布的完整快照。
```

业务环境变量由 `decode` 绑定，优先于远端和本地值。省略 `config_center` 或将 `type` 设为 `static` 即可只用本地文件。

etcd 首次读取失败、key 缺失或远端 YAML 无法合并时，服务使用本地配置启动。业务解码器拒绝启动配置时，加载器关闭配置源并返回错误。监听期间遇到无效更新，服务保留上一份有效快照。删除 key 后，服务重新加载本地文件和环境变量；重新创建 key 后，服务恢复使用远端配置。连接中断期间也遵循相同规则，重连时以 key 的当前状态为准。

`Watch` 串行调用回调。etcd 节点失去 leader 时，监听会退出并重新同步。连续失败时，重试间隔在逐步扩大的时间窗口内随机选取，上限为 30 秒，成功同步后恢复初始间隔。取消监听后，可以用新的 context 再次调用 `Watch`，新回调会在首次成功同步时收到当前快照。服务应将快照视为只读，并在回调外调用 `Close`。

## 上报配置采纳状态

服务启用初始快照后，调用 `result.WatchApplied(ctx, apply)`。设置环境变量 `GOAIRIX_CONFIG_STATUS_FILE` 可指定状态文件，父目录应已存在且服务可写。方法在返回前上报启动时实际使用的快照，随后按更新顺序原子替换 JSON 文件。写入失败会记录日志，服务继续运行。

`apply` 的签名是 `func(*Settings) ([]string, error)`。应用全部配置后返回 `nil, nil`。部分字段需要重启时，返回当前运行时与候选配置之间仍待重启的字段名。应用失败时返回错误。遇到重连或重复内容，回调可能再次收到尚未完全采纳的快照，应支持重试。

状态文件包含 `schema`（当前为 1）、`pid`、`source`、`key`、`cluster_id`、`observed_revision`、`applied_revision` 和 `state`。`pid` 是写入进程在自身 PID 命名空间中的进程号。`key` 是版本源声明可公开的键名，其他源留空。etcd 集群 ID 为小写十六进制。观测版本取 key 的 ModRevision，收到删除事件时取删除版本，重新读取发现 key 缺失时为 0。

| state | 含义 |
| --- | --- |
| `applied` | 运行时已完整采用该版本的有效配置。仅注释或被环境变量覆盖的值变化也会更新版本号。 |
| `rejected` | YAML、业务解码或应用失败。记录同一集群内最近一次完整采纳的版本。 |
| `restart_required` | 回调报告部分字段需要重启。记录同一集群内最近一次完整采纳的版本。 |
| `local` | 运行时已使用本地配置，完整采纳的远端版本为 0。已配置远端时保留源类型和 key。 |

## 接入其他配置中心

在 `source/<name>/` 建立独立 Go 模块，将后端 SDK 放入该模块的 go.mod。实现核心模块的 `config.Source` 接口，并在包初始化时调用 `config.Register(name, open)`。`open` 接收 `config_center.<name>` 对应的 Viper 配置，返回源实例和配置位置。

`Load` 读取完整 YAML。`Watch` 在每次连接时先同步当前配置，再按顺序交付后续更新，直到上下文取消或连接中断。确认配置不存在或被删除时，调用 `apply(nil)` 恢复本地配置。读取失败时返回错误，核心模块会保留快照并重试。各后端自行处理订阅起点，核心模块负责重新连接、解码和发布快照。`Close` 释放实例资源。

需要跟踪版本的后端可同时实现 `config.RevisionSource`，以 `config.Snapshot` 交付集群标识、key 的修订号及缺失状态。`AdoptionKey()` 返回允许写入状态文件的标识。连接串、签名 URL 和凭据应保留在源内部，无法提供公开键名时返回空字符串。
