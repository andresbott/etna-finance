<script setup lang="ts">
import Card from 'primevue/card'
</script>

<template>
    <div class="doc-page">
        <Card>
            <template #title>Category Rules</template>
            <template #content>
                <div class="doc-content">
                    <section>
                        <h3>Overview</h3>
                        <p>
                            Category rules automatically assign
                            <router-link to="/docs/concepts/categories">categories</router-link> to
                            transactions based on their description. This is especially useful when
                            importing transactions from CSV files — instead of categorizing each one
                            by hand, rules do the work for you.
                        </p>
                    </section>

                    <section>
                        <h3>Rules of a category</h3>
                        <p>
                            The rules belong to a category. Each category has a list of
                            <strong>patterns</strong>, which you edit in the
                            <strong>Rules</strong> tab of the category dialog under
                            <router-link to="/settings/categories"
                                >Settings &gt; Categories</router-link
                            >. If any pattern of a category matches the description of a
                            transaction, the transaction gets that category.
                        </p>
                        <p>
                            For example, you could give the <em>Groceries</em> category the patterns
                            <em>whole foods</em>, <em>lidl</em>, and <em>aldi</em>. Any imported
                            expense whose description contains one of those strings is then
                            categorized as Groceries.
                        </p>
                        <p>
                            Expense categories match only expenses, and income categories match only
                            income.
                        </p>
                    </section>

                    <section>
                        <h3>Patterns</h3>
                        <p>
                            Each pattern can be either a simple text match or a regular expression:
                        </p>
                        <ul>
                            <li>
                                <strong>Text match</strong> — A case-insensitive substring search.
                                For example, the pattern <em>amazon</em> matches any description
                                containing "amazon", "Amazon", or "AMAZON".
                            </li>
                            <li>
                                <strong>Regex</strong> — A full regular expression for more advanced
                                matching, such as matching multiple variations or enforcing word
                                boundaries.
                            </li>
                        </ul>
                    </section>

                    <section>
                        <h3>Conflicts</h3>
                        <p>
                            When the patterns of two categories match the same transaction, the
                            preview shows an error that names both categories and their patterns.
                            The rules give no category to that transaction.
                        </p>
                        <p>
                            To solve a conflict, correct the patterns so that only one category
                            matches. For example, <em>amazon</em> and <em>amazon prime</em> both
                            match the description "AMAZON PRIME". Replace the broader pattern with a
                            more specific one, such as <em>amazon marketplace</em>.
                        </p>
                    </section>

                    <section>
                        <h3>Re-applying rules</h3>
                        <p>
                            After you add or change patterns, you can apply them to the transactions
                            that you already have. Click <strong>Re-apply rules</strong> under
                            <router-link to="/settings/categories"
                                >Settings &gt; Categories</router-link
                            >. The preview shows which categories would change, and you select the
                            changes to apply. The refresh button of a category does the same for the
                            rules of that category only.
                        </p>
                    </section>
                </div>
            </template>
        </Card>
    </div>
</template>

<style src="../doc-content.css"></style>
