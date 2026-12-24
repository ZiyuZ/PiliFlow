package app

import (
	"fmt"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
)

var categories = []string{"推荐", "科技", "动画", "音乐", "影视", "竖屏测试"}

type film struct {
	caption, title, author, views string
	category, seconds             int
	ratio                         float32
}

const (
	wide   = 21.0 / 9
	normal = 16.0 / 9
	tall   = 9.0 / 16
)

var catalog = []film{
	{"山海之间", "在川西等一场日照金山，海拔四千米的清晨", "行走的阿岚", "132万", 4, 968, wide},
	{"深夜电台", "午夜城市爵士乐｜适合独处时听的现场录音", "橘子唱片行", "86.3万", 3, 2584, normal},
	{"落日飞车", "逐帧手绘的夏天，末班车驶向橘色海岸", "咕噜动画社", "47.2万", 2, 326, normal},
	{"星际回声", "如果太阳突然消失，地球还能撑多久？", "星球研究所", "215万", 1, 762, normal},
	{"风起稻田", "竖屏短片｜跟着风，从山巅一路滑向田野", "一颗麦粒", "8.6万", 5, 84, tall},
	{"黑胶往事", "拆开一台老唱机，看看声音是怎样留下来的", "极客茶室", "23万", 1, 937, normal},
	{"霓虹之下", "电影里的香港，为什么总在下雨？", "镜头里的光", "91万", 4, 1124, wide},
	{"月球来信", "毕业动画短片《来自月背的一封信》", "青空放映室", "18.9万", 2, 437, normal},
	{"北纬三十", "横穿无人区，拍到了雪山上空的银河", "野外相簿", "56万", 4, 1256, wide},
	{"潮汐", "海边即兴钢琴，浪花就是最好的节拍器", "阿鹿的琴房", "12万", 3, 284, normal},
	{"东京散步", "下班后的十分钟，穿过新宿的小巷", "风景收集员", "7.4万", 5, 61, tall},
	{"深空之眼", "一张宇宙照片，究竟要曝光多少个小时？", "望远镜计划", "66万", 1, 529, normal},
	{"云端之上", "用一万张原画，画出云层里的一座小镇", "画画的小鱼", "32万", 2, 683, normal},
	{"雨夜归途", "雨声与大提琴，在空旷的车站重逢", "晚风乐团", "19万", 3, 302, normal},
	{"未来城市", "从楼顶花园到地下物流，想象二十年后的城市", "造物公园", "38万", 1, 896, wide},
	{"遥远星球", "没有对白的科幻片，靠什么讲完一个故事？", "光影手记", "42万", 4, 1105, wide},
	{"雪线", "竖屏滑雪第一视角，一镜到底冲下粉雪坡", "白色季节", "6万", 5, 135, tall},
	{"海风来信", "民谣吉他翻奏｜在旧码头等一班渡轮", "半岛录音棚", "15万", 3, 220, normal},
	{"夜行列车", "二维动画练习：让车窗外的灯光流动起来", "小满手绘", "5万", 2, 306, normal},
	{"土星光环", "在家搭一台望远镜，第一次看清了土星环", "工坊日常", "54万", 1, 1478, normal},
	{"湖畔小屋", "没有旁白的四季，记录一座湖的颜色", "慢慢看世界", "17万", 4, 1876, wide},
	{"旋律实验", "只用厨房的声音，能做出一首歌吗？", "声音切片", "48万", 3, 634, normal},
	{"街角", "竖屏城市速写，六十秒画完一条老街", "铅笔盒", "9万", 5, 60, tall},
	{"银河渡口", "独立动画｜一只猫的星际旅行", "有猫工作室", "28万", 2, 718, normal},
	{"长焦之美", "压缩感从哪里来？三组镜头实拍对比", "取景框外", "36万", 1, 688, normal},
	{"午后唱片", "一把木吉他和一座安静的旧书店", "迟迟音乐", "7万", 3, 326, normal},
	{"灯火人间", "一条街的二十四小时，城市纪录片幕后", "拾光影像", "14万", 4, 1209, wide},
	{"行星漫游", "从分镜到成片，宇宙背景是怎样画出来的", "纸上星河", "26万", 2, 948, normal},
	{"薄雾", "竖屏延时｜山谷醒来之前的五分钟", "朝露摄影", "4万", 5, 79, tall},
	{"磁带记忆", "修复一台随身听，重拾磁带年代的声音", "复古研究室", "13万", 1, 782, normal},
}

func (f film) snapshot() tabs.VideoSnapshot {
	return tabs.VideoSnapshot{ID: f.caption, Title: f.title, Author: f.author, DurationSec: float64(f.seconds)}
}

func aspect(id string) float32 {
	for _, f := range catalog {
		if f.caption == id {
			return f.ratio
		}
	}
	return normal
}

func stamp(t time.Duration) string {
	sec := int(t.Seconds())
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}

func card(v tabs.VideoSnapshot) w.Card {
	for i, f := range catalog {
		if f.caption == v.ID {
			date := fmt.Sprintf("%d 天前", 1+i/3)
			if i < 4 {
				date = fmt.Sprintf("%d 小时前", i*2+1)
			}
			return w.Card{Title: v.Title, Author: v.Author, Views: f.views, Date: date, Duration: stamp(time.Duration(f.seconds) * time.Second), Caption: f.caption, Art: i}
		}
	}
	caption := "本地视频"
	if v.LocalPath == "" {
		caption = v.ID
	}
	return w.Card{Title: v.Title, Author: v.Author, Caption: caption, Duration: stamp(time.Duration(v.PositionSec) * time.Second), Date: "最近观看"}
}
