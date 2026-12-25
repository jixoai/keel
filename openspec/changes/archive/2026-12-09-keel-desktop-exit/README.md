# keel-desktop-exit

托盘退出即产品完全退出：native 经 POST /v1/runtime/shutdown 通知 host，host 顺序停止 serve/worker 并回收 native 进程树（Windows Job Object），修复 issue #75 的孤儿进程。
