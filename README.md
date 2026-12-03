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

业务环境变量由 decode 绑定，优先于远端和本地值。省略 config_center 或将 type 设为 static 即可只用本地文件。etcd 首次读取失败时使用本地值，启动 Watch 后可在连接恢复时更新。非法更新保留上一份有效快照。Watch 串行调用回调，服务应将快照视为只读，在回调外调用 Close。


## 接入其他配置中心

在 `source/<name>/` 建立独立 Go 模块，将后端 SDK 放入该模块的 go.mod。实现核心模块的 `config.Source` 接口，并在包初始化时调用 `config.Register(name, open)`。`open` 接收 `config_center.<name>` 对应的 Viper 配置，返回源实例和配置位置。

`Load` 读取完整 YAML。`Watch` 在每次连接时先同步当前配置，再按顺序交付后续更新，直到上下文取消或连接中断。各后端自行处理订阅起点，核心模块负责重新连接、解码和发布快照。`Close` 释放实例资源。
