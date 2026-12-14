# 设计规范

## 简介

本设计规范是使用 UI UX Pro Max 工具生成的，包含以下特点：

1. **卡片式布局**：浅灰背景 + 白色圆角卡片 + 柔和阴影
2. **配色方案**：主色调科技感蓝/绿，状态色：在线绿、离线红
3. **字体搭配**：清晰易读的无衬线字体
4. **浅色/深色模式**：两套完整样式
5. **可落地的CSS/样式代码**：直接可用于项目

## 目录结构

```
design-system/
├── design-tokens.json    # 设计令牌文件
├── styles.css            # 样式文件
├── example.html          # 示例文件
└── README.md             # 说明文档
```

## 设计令牌

设计令牌定义了设计系统的核心变量，包括：

- **颜色**：主色调（蓝、绿）、状态色、背景色、卡片色、文本色等
- **排版**：字体家族、字体大小、字重、行高
- **间距**：各种间距尺寸
- **圆角**：不同尺寸的圆角
- **阴影**：不同强度的阴影

## 样式使用

### 引入样式

```html
<link rel="stylesheet" href="path/to/design-system/styles.css">
```

### 字体引入

```html
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600;700&display=swap" rel="stylesheet">
```

### 模式切换

```javascript
// 模式切换功能
const modeToggle = document.getElementById('modeToggle');
const body = document.body;

// 切换模式
modeToggle.addEventListener('click', () => {
  body.classList.toggle('dark');
  // 可以添加图标切换逻辑
});
```

## 组件示例

### 卡片

```html
<div class="card">
  <h3>卡片标题</h3>
  <div class="divider"></div>
  <p>卡片内容</p>
</div>
```

### 按钮

```html
<button class="btn btn-primary">主要按钮</button>
<button class="btn btn-secondary">次要按钮</button>
```

### 输入框

```html
<input type="text" class="input" placeholder="请输入内容">
```

### 状态色

```html
<span class="status-online">在线</span>
<span class="status-offline">离线</span>
```

## 响应式设计

设计规范支持响应式布局，通过以下类名实现：

- `grid-cols-1`：1列布局
- `md:grid-cols-2`：中等屏幕以上2列布局
- `lg:grid-cols-3`：大屏幕以上3列布局

## 辅助类

设计规范提供了丰富的辅助类，包括：

- **间距**：`mt-*`、`mb-*`、`p-*` 等
- **文本**：`text-center`、`text-left`、`text-right` 等
- **弹性布局**：`flex`、`flex-col`、`items-center`、`justify-center` 等
- **间隙**：`gap-*` 等

## 示例

查看 `example.html` 文件，了解设计规范的完整使用示例。

## 浏览器兼容性

设计规范兼容现代浏览器，包括：

- Chrome
- Firefox
- Safari
- Edge

## 许可证

本设计规范采用 MIT 许可证。