# goairix/config

Go 服务通过本地 YAML 启动，可选用 etcd 中的一份 YAML 覆盖同名字段。每个服务使用自己的配置类型和 key。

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
