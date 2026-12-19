import SwiftUI

/// The strip of the Nauka tab: one capsule for each segment, then the number of due cards with no segment.
struct QueueStripView: View {
    let strip: QueueStrip

    var body: some View {
        HStack(spacing: 4) {
            ForEach(strip.segments.enumerated(), id: \.offset) { _, segment in
                Capsule()
                    .fill(color(segment))
                    .frame(height: segment == .current ? 12 : 9)
            }
            if strip.more > 0 {
                Text(verbatim: "+\(strip.more)").font(.caption.bold()).foregroundStyle(.secondary)
            }
        }
        .animation(.spring(duration: 0.3, bounce: 0.25), value: strip.segments)
        // The count in the top bar gives the same fact.
        .accessibilityHidden(true)
    }

    private func color(_ segment: QueueStrip.Segment) -> Color {
        switch segment {
        case .current: Theme.accent
        case .good: Theme.good
        case .almost: Theme.almost
        case .miss: Theme.miss
        case .heavy: Theme.heavy
        case .waiting: Theme.waiting
        }
    }
}

/// The card of the Nauka tab: the prompt before the grade, the answer after it. The edges of the next cards show under it.
struct StudyCardView: View {
    let card: Components.Schemas.StudyCard
    let direction: Components.Schemas.Direction
    let review: Components.Schemas.Review?
    /// The text that the learner sent. The gap of a grammar card shows it.
    let answer: String
    /// The number of card edges under the card: 0, 1 or 2.
    let edges: Int
    let canSwipe: Bool
    var rewardXP: Int? = nil
    var comboBonus: Bool = false
    let next: () -> Void

    /// The horizontal offset of the card during a swipe.
    @State private var offset: CGFloat = 0
    @State private var cardWidth: CGFloat = 360
    @State private var dismissOpacity: Double = 1
    @State private var dismissed = false
    @State private var shakeTrigger: CGFloat = 0
    @State private var popScale: CGFloat = 1
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                switch review?.grade {
                case .correct: gradeLabel(praiseLabel, systemImage: "checkmark.circle.fill", color: Theme.good)
                case .almost: gradeLabel("Prawie dobrze", systemImage: "exclamationmark.circle.fill", color: Theme.almost)
                case .again: gradeLabel("Powtórz", systemImage: "xmark.circle.fill", color: Theme.miss)
                case nil:
                    Chip(
                        card.card.kind.displayLabel,
                        color: card.card.kind.badgeColor,
                        systemImage: card.card.kind.systemImage
                    )
                }
                Spacer(minLength: 4)
                if review?.grade == .almost || review?.grade == .again {
                    Label(card.weightText, systemImage: "scalemass")
                        .font(.caption.bold())
                        .padding(.horizontal, 8)
                        .padding(.vertical, 3)
                        .background(border.opacity(0.15), in: Capsule())
                }
                if review != nil, let rewardXP, rewardXP > 0 {
                    Chip(
                        "+\(rewardXP) XP",
                        color: comboBonus ? Theme.flame : Theme.gold,
                        systemImage: comboBonus ? "bolt.fill" : "star.fill"
                    )
                    .transition(.scale(scale: 0.7).combined(with: .opacity))
                }
            }
            content
        }
        .cardStyle(border: border)
        .scaleEffect(popScale)
        .modifier(ShakeEffect(shakes: shakeTrigger))
        .offset(x: reduceMotion ? 0 : offset)
        .rotationEffect(reduceMotion ? .zero : .degrees(offset / 20))
        .opacity(dismissOpacity)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { cardWidth = $0 }
        .simultaneousGesture(swipe, isEnabled: canSwipe && !dismissed)
        .onChange(of: review?.grade) { _, grade in
            guard !reduceMotion, let grade else { return }
            switch grade {
            case .correct:
                withAnimation(.spring(duration: 0.18, bounce: 0.45)) {
                    popScale = 1.03
                } completion: {
                    withAnimation(.spring(duration: 0.25)) {
                        popScale = 1
                    }
                }
            case .again:
                withAnimation(.easeInOut(duration: 0.36)) {
                    shakeTrigger += 3
                }
            case .almost:
                break
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityActions {
            if canSwipe && !dismissed {
                Button("Dalej", action: next)
            }
        }
        .background {
            ForEach(0..<edges, id: \.self) { edge in
                RoundedRectangle(cornerRadius: 24)
                    .fill(Theme.surface)
                    .strokeBorder(Theme.line, lineWidth: 2)
                    .padding(.horizontal, CGFloat(edge + 1) * 12)
                    .offset(y: CGFloat(edge + 1) * 10)
                    .zIndex(Double(-edge))
            }
        }
        .padding(.bottom, CGFloat(edges) * 10)
    }

    /// A horizontal drag moves the card. A long or fast drag sends the card out of the screen and shows the next card.
    private var swipe: some Gesture {
        DragGesture(minimumDistance: 20)
            .onChanged { drag in
                guard !dismissed else { return }
                // A vertical drag scrolls the screen.
                if abs(drag.translation.width) > abs(drag.translation.height) {
                    offset = drag.translation.width
                }
            }
            .onEnded { drag in
                guard !dismissed else { return }
                let thrown = offset * drag.predictedEndTranslation.width > 0 && abs(drag.predictedEndTranslation.width) > 300
                if abs(offset) > 100 || thrown {
                    dismissed = true
                    if reduceMotion {
                        withAnimation(.easeOut(duration: 0.2)) {
                            dismissOpacity = 0
                        } completion: {
                            next()
                        }
                    } else {
                        withAnimation(.easeOut(duration: 0.2)) {
                            offset = offset > 0 ? cardWidth + 100 : -(cardWidth + 100)
                        } completion: {
                            next()
                        }
                    }
                } else {
                    withAnimation(.spring) { offset = 0 }
                }
            }
    }

    /// Deterministic gender-neutral praise picked per card so it stays stable while the review is on screen.
    private var praiseLabel: LocalizedStringKey {
        let phrases: [LocalizedStringKey] = ["Świetnie!", "Brawo!", "Celnie!", "Idealnie!"]
        let hash = card.card.id.unicodeScalars.reduce(0) { ($0 &* 31) &+ Int($1.value) }
        return phrases[abs(hash) % phrases.count]
    }

    private var border: Color {
        switch review?.grade {
        case nil: Theme.line
        case .correct: Theme.good
        case .almost: Theme.almost
        case .again: Theme.miss
        }
    }

    private func gradeLabel(_ title: LocalizedStringKey, systemImage: String, color: Color) -> some View {
        Label {
            Text(title)
        } icon: {
            Image(systemName: systemImage).foregroundStyle(color)
        }
        .font(.headline)
    }

    @ViewBuilder private var content: some View {
        if let review {
            if card.card.grammar != nil {
                GrammarAnswer(examplePl: card.card.examplePl, answer: answer, review: review)
            } else {
                Text(direction == .ruPl ? card.card.ru : card.card.pl).font(.subheadline).foregroundStyle(.secondary)
                Text(review.correction).font(.title.bold())
                Text(direction == .ruPl ? card.card.examplePl : card.card.exampleRu)
                Text(direction == .ruPl ? card.card.exampleRu : card.card.examplePl).foregroundStyle(.secondary)
                if let explanation = review.explanation {
                    Text(explanation).foregroundStyle(.secondary)
                }
            }
        } else if let grammar = card.card.grammar {
            GrammarPrompt(examplePl: card.card.examplePl, hint: grammar.hint)
        } else {
            switch direction {
            case .ruPl:
                Text(card.card.ru).font(.title.bold())
                Text(card.card.meaningRu).foregroundStyle(.secondary)
                Text(card.card.exampleRu)
            case .plRu:
                Text(card.card.pl).font(.title.bold())
                Text(card.card.examplePl)
            }
        }
    }
}
