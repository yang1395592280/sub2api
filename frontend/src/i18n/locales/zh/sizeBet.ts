export default {
  "nav": "猜大小游戏",
  "statsNav": "竞猜统计",
  "title": "猜大小游戏",
  "heroSubtitle": "在截止前完成选择，等待系统随机开奖",
  "backToGameCenter": "返回游戏中心",
  "pointsBalance": "剩余积分：{points}",
  "pointsBalanceLabel": "剩余积分",
  "countdownLabel": "本局开奖倒计时",
  "betClosesIn": "参与倒计时",
  "seedTitle": "种子承诺",
  "phase": {
    "betting": "参与中",
    "closed": "等待开奖",
    "preparing": "准备中",
    "maintenance": "维护中"
  },
  "countdownHint": {
    "betting": "距离封盘还有 {seconds} 秒",
    "closed": "本局已封盘，等待系统开奖",
    "preparing": "下一局准备中"
  },
  "loadError": {
    "badge": "加载失败",
    "title": "活动加载失败",
    "description": "当前无法获取活动数据，请检查网络后重试。"
  },
  "dealer": {
    "title": "系统开奖区",
    "roundLabel": "第 {round} 期",
    "probability": "概率：小 {small}% / 中 {mid}% / 大 {big}%",
    "odds": "赔率：小 {small}x / 中 {mid}x / 大 {big}x",
    "duration": "每局 {seconds} 秒，前 {close} 秒可参与"
  },
  "player": {
    "title": "我的选择",
    "currentSelection": "当前选择",
    "pending": "待参与",
    "myBet": "已参与 {direction} / {stake}",
    "chooseDirection": "选择方向",
    "chooseStake": "选择参与积分",
    "customStake": "自定义积分",
    "customStakeHint": "可输入 {min} 到 {max} 之间的整数积分",
    "submit": "确认参与",
    "submitting": "提交中...",
    "openHint": "当前还在参与时间内",
    "closedHint": "当前已截止，等待开奖",
    "placedHint": "本局已参与，等待结果",
    "selectDirection": "请选择参与方向",
    "selectStake": "请选择参与积分",
    "placedSuccess": "参与成功"
  },
  "rules": {
    "title": "活动说明"
  },
  "previousRound": {
    "title": "上期开奖结果",
    "empty": "暂无最近开奖",
    "result": "第 {round} 期 {number} 点 / {direction}",
    "reveal": "服务端种子：{seed}"
  },
  "rounds": {
    "title": "开奖结果",
    "empty": "暂无开奖记录",
    "roundLabel": "第 {round} 期",
    "result": "结果：{number} / {direction}"
  },
  "resultNotice": {
    "title": "本局结果",
    "subtitle": "系统会在这里固定展示最近一次结算结果"
  },
  "history": {
    "title": "我的参与记录",
    "subtitle": "查看最近参与记录与开奖结果",
    "refreshFailed": "最新记录暂未同步，请稍后重试。",
    "refreshRetry": "重试同步",
    "toggleMore": "展开更多",
    "toggleLess": "收起记录",
    "empty": "暂无参与记录",
    "roundLabel": "第 {round} 期",
    "selection": "我的选择：{direction}",
    "result": "开奖结果：{number} / {direction}",
    "pendingResult": "开奖结果待同步",
    "pendingAmount": "待开奖",
    "refundedAmount": "已退回 {amount}",
    "status": {
      "placed": "待结算",
      "won": "已获得奖励",
      "lost": "未获得奖励",
      "refunded": "已退回"
    }
  },
  "resultModal": {
    "title": "结果通知",
    "close": "知道了",
    "roundLabel": "第 {round} 期",
    "result": "本期结果：{number} / {direction}",
    "selection": "你的选择：{direction} / {stake}",
    "summary": {
      "won": "本次获得奖励 {amount}",
      "lost": "本次结果 {amount}",
      "refunded": "本次已退回 {amount}"
    },
    "message": {
      "won": "系统已完成本局结算，你获得了奖励。",
      "lost": "系统已完成本局结算，本次未获得奖励。",
      "refunded": "本局已退回参与积分，请留意后续开放时间。"
    }
  },
  "maintenance": {
    "title": "活动暂未开启",
    "description": "管理员已关闭该活动，开启后这里会自动恢复倒计时与参与面板。"
  },
  "statsPage": {
    "title": "竞猜统计",
    "description": "按日期查看竞猜整体参与情况和用户盈亏排行",
    "subtitle": "这里展示后台统计中的公开数据，方便用户查看每日整体参与概览。",
    "date": "统计日期",
    "rank": "排名",
    "emptyTitle": "暂无统计数据",
    "emptyDescription": "当前日期还没有可展示的竞猜统计"
  },
  "market": {
    "title": "本期下注盘口",
    "locked": "本期下注后可查看各方向的下注人数。",
    "bettors": "{count} 人下注"
  },
  "balanceLadder": {
    "title": "筹码余额天梯",
    "description": "按猜大小玩家当前持有的筹码排序，匿名展示前 20 位。",
    "player": "玩家",
    "anonymous": "匿名玩家",
    "me": "我",
    "balance": "筹码余额",
    "empty": "暂无可上榜的玩家。",
    "loadError": "暂时无法加载天梯排行，请刷新重试。"
  },
  "directions": {
    "small": "小",
    "mid": "中",
    "big": "大"
  }
}
