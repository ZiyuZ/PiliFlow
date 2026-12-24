package app

import (
	"fmt"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
)

var categories = []string{"推荐", "番剧", "国创", "科技", "知识", "游戏", "动画", "音乐", "影视", "生活", "美食", "汽车", "竖屏"}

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
	{"山海之间", "在川西等一场日照金山，海拔四千米的清晨", "行走的阿岚", "132万", 9, 968, wide},
	{"深夜电台", "午夜城市爵士乐｜适合独处时听的现场录音", "橘子唱片行", "86.3万", 7, 2584, normal},
	{"落日飞车", "逐帧手绘的夏天，末班车驶向橘色海岸", "咕噜动画社", "47.2万", 6, 326, normal},
	{"星际回声", "如果太阳突然消失，地球还能撑多久？", "星球研究所", "215万", 4, 762, normal},
	{"风起稻田", "竖屏短片｜跟着风，从山巅一路滑向田野", "一颗麦粒", "8.6万", 12, 84, tall},
	{"黑胶往事", "拆开一台老唱机，看看声音是怎样留下来的", "极客茶室", "23万", 3, 937, normal},
	{"霓虹之下", "电影里的香港，为什么总在下雨？", "镜头里的光", "91万", 8, 1124, wide},
	{"月球来信", "毕业动画短片《来自月背的一封信》", "青空放映室", "18.9万", 6, 437, normal},
	{"北纬三十", "横穿无人区，拍到了雪山上空的银河", "野外相簿", "56万", 8, 1256, wide},
	{"潮汐", "海边即兴钢琴，浪花就是最好的节拍器", "阿鹿的琴房", "12万", 7, 284, normal},
	{"东京散步", "下班后的十分钟，穿过新宿的小巷", "风景收集员", "7.4万", 12, 61, tall},
	{"深空之眼", "一张宇宙照片，究竟要曝光多少个小时？", "望远镜计划", "66万", 4, 529, normal},
	{"云端之上", "用一万张原画，画出云层里的一座小镇", "画画的小鱼", "32万", 6, 683, normal},
	{"雨夜归途", "雨声与大提琴，在空旷的车站重逢", "晚风乐团", "19万", 7, 302, normal},
	{"未来城市", "从楼顶花园到地下物流，想象二十年后的城市", "造物公园", "38万", 3, 896, wide},
	{"遥远星球", "没有对白的科幻片，靠什么讲完一个故事？", "光影手记", "42万", 8, 1105, wide},
	{"雪线", "竖屏滑雪第一视角，一镜到底冲下粉雪坡", "白色季节", "6万", 12, 135, tall},
	{"海风来信", "民谣吉他翻奏｜在旧码头等一班渡轮", "半岛录音棚", "15万", 7, 220, normal},
	{"夜行列车", "二维动画练习：让车窗外的灯光流动起来", "小满手绘", "5万", 6, 306, normal},
	{"土星光环", "在家搭一台望远镜，第一次看清了土星环", "工坊日常", "54万", 3, 1478, normal},
	{"湖畔小屋", "没有旁白的四季，记录一座湖的颜色", "慢慢看世界", "17万", 9, 1876, wide},
	{"旋律实验", "只用厨房的声音，能做出一首歌吗？", "声音切片", "48万", 7, 634, normal},
	{"街角", "竖屏城市速写，六十秒画完一条老街", "铅笔盒", "9万", 12, 60, tall},
	{"银河渡口", "独立动画｜一只猫的星际旅行", "有猫工作室", "28万", 6, 718, normal},
	{"长焦之美", "压缩感从哪里来？三组镜头实拍对比", "取景框外", "36万", 3, 688, normal},
	{"午后唱片", "一把木吉他和一座安静的旧书店", "迟迟音乐", "7万", 7, 326, normal},
	{"灯火人间", "一条街的二十四小时，城市纪录片幕后", "拾光影像", "14万", 8, 1209, wide},
	{"行星漫游", "从分镜到成片，宇宙背景是怎样画出来的", "纸上星河", "26万", 6, 948, normal},
	{"薄雾", "竖屏延时｜山谷醒来之前的五分钟", "朝露摄影", "4万", 12, 79, tall},
	{"磁带记忆", "修复一台随身听，重拾磁带年代的声音", "复古研究室", "13万", 3, 782, normal},
	{"夏日信箱", "番剧放映室｜海边小镇的最后一个暑假", "新番速递", "58万", 1, 1432, normal},
	{"雨中约定", "春季新番导览，五部值得追的日常番", "追番笔记", "12万", 1, 520, normal},
	{"长安夜话", "国创幕后｜用水墨画重现长安灯会", "山河绘卷", "64万", 2, 834, wide},
	{"剑起云间", "国产动画短篇集｜少年出山", "云间工作室", "72万", 2, 1080, normal},
	{"林间冒险", "独立游戏试玩，藏在森林深处的谜题", "墨绿手柄", "24万", 5, 1260, normal},
	{"海岛营地", "沙盒生存挑战，从零搭建海岛基地", "周末玩家", "34万", 5, 970, normal},
	{"一碗阳春面", "葱油的火候，决定一碗面的香气", "巷口厨房", "32万", 10, 403, normal},
	{"夜市烟火", "从傍晚吃到深夜，泉州小吃地图", "寻味阿禾", "45万", 10, 823, normal},
	{"沿海试驾", "山路与城市通勤，旅行车一周体验", "风挡之外", "21万", 11, 910, wide},
	{"车库时光", "一台老车的底盘翻新全过程", "车库小林", "16万", 11, 708, normal},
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
	if v.BVID != "" {
		c := w.Card{Title: v.Title, Author: v.Author, CoverURL: v.CoverURL}
		if v.DurationSec > 0 {
			c.Duration = durationLabel(v)
		}
		return c
	}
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
